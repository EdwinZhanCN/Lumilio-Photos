package ops_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/trash"
)

func TestRestoreMovesTheFilesBackAndKeepsTheIdentity(t *testing.T) {
	r := newRig(t)
	a := r.photo(r.alice, "d/a.jpg")
	if _, err := r.svc.Delete(r.dl(), r.admin(), []id.ID{a.Asset}, ""); err != nil {
		t.Fatal(err)
	}
	got, err := r.svc.Restore(r.dl(), r.admin(), []id.ID{a.Asset}, "r1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Files != 1 || len(got.Renamed) != 0 {
		t.Fatalf("result %+v", got)
	}
	if !r.exists("d/a.jpg") || len(r.trashFiles()) != 0 || r.infoRecords() != 0 {
		t.Fatalf("files: original %v trash %v records %d", r.exists("d/a.jpg"), r.trashFiles(), r.infoRecords())
	}
	e := r.entry(a.Entry)
	if e.state != asset.EntryPresent || e.asset != a.Asset {
		t.Fatalf("entry %+v", e)
	}
	if n := r.cat.retained(true) + r.cat.retained(false); n != 0 {
		t.Fatalf("retention rows: %d", n)
	}
	if n := r.cat.journalsWhere(func(j trash.OperationRow) bool {
		return j.Kind == trash.KindRestoreAssets && j.Status == trash.StatusCompleted
	}); n != 1 {
		t.Fatalf("restore journals: %d", n)
	}
}

// INV-28: a taken path is never overwritten; the file takes the first free
// sibling name, which the result reports.
func TestRestoreNeverOverwritesATakenPath(t *testing.T) {
	r := newRig(t)
	a := r.photo(r.alice, "d/a.jpg")
	if _, err := r.svc.Delete(r.dl(), r.admin(), []id.ID{a.Asset}, ""); err != nil {
		t.Fatal(err)
	}
	r.fx.Write(t, "d/a.jpg", "the user's new file", 0o644)
	r.fx.Write(t, "d/a (restored).jpg", "taken too", 0o644)
	got, err := r.svc.Restore(r.dl(), r.admin(), []id.ID{a.Asset}, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Renamed) != 1 || got.Renamed[0].Original != "d/a.jpg" || got.Renamed[0].Restored != "d/a (restored 2).jpg" || got.Renamed[0].Asset != a.Asset {
		t.Fatalf("renamed %+v", got.Renamed)
	}
	if b, _ := os.ReadFile(filepath.Join(r.fx.Dir, "d", "a.jpg")); string(b) != "the user's new file" {
		t.Fatal("the user's file was overwritten")
	}
	if !r.exists("d/a (restored 2).jpg") {
		t.Fatal("the restored file is not at its sibling name")
	}
	if e := r.entry(a.Entry); e.path != "d/a (restored 2).jpg" {
		t.Fatalf("entry path %q", e.path)
	}
}

func TestRestoreOfWhatIsNotTrashedOrIsGone(t *testing.T) {
	r := newRig(t)
	a := r.photo(r.alice, "d/a.jpg")
	_, err := r.svc.Restore(r.dl(), r.admin(), []id.ID{a.Asset}, "")
	rejection(t, err, trash.ReasonNotTrashed)
	if _, err := r.svc.Delete(r.dl(), r.admin(), []id.ID{a.Asset}, ""); err != nil {
		t.Fatal(err)
	}
	for _, f := range r.trashFiles() {
		_ = f
	}
	if err := filepath.WalkDir(filepath.Join(r.fx.Dir, ".lumilio", "trash", "files"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			return os.Remove(p)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	_, err = r.svc.Restore(r.dl(), r.admin(), []id.ID{a.Asset}, "")
	rejection(t, err, trash.ReasonTrashFileMissing)
	if e := r.entry(a.Entry); e.state != asset.EntryTrashed {
		t.Fatalf("entry %+v", e)
	}
}

// R8: a restore whose records could not be removed and journal could not be
// finished stays at catalog_committed; the request still succeeded and the
// recovery pass finishes it (R11).
func TestRestoreFinishedByRecovery(t *testing.T) {
	r := newRig(t)
	a := r.photo(r.alice, "d/a.jpg")
	if _, err := r.svc.Delete(r.dl(), r.admin(), []id.ID{a.Asset}, ""); err != nil {
		t.Fatal(err)
	}
	r.cat.finishRestore = errors.New("writer deadline")
	if _, err := r.svc.Restore(r.dl(), r.admin(), []id.ID{a.Asset}, ""); err != nil {
		t.Fatalf("the request succeeded: %v", err)
	}
	if n := r.cat.journalsWhere(func(j trash.OperationRow) bool {
		return j.Status == trash.StatusRunning && j.Phase == trash.PhaseCatalogCommitted
	}); n != 1 {
		t.Fatalf("running journals: %d", n)
	}
	if err := r.svc.Recover(r.dl()); err != nil {
		t.Fatal(err)
	}
	if n := r.cat.journalsWhere(func(j trash.OperationRow) bool {
		return j.Kind == trash.KindRestoreAssets && j.Status == trash.StatusCompleted
	}); n != 1 {
		t.Fatalf("completed restore journals: %d", n)
	}
	if n := r.cat.count("restore_assets", "succeeded"); n != 1 {
		t.Fatalf("audit rows: %d", n)
	}
}

// R11 per move: a restore killed after the file moved but before the commit is
// finished from the disk: the entry becomes present at the restored path.
func TestRecoveryCommitsARestoredFileFromTheDisk(t *testing.T) {
	r := newRig(t)
	a := r.photo(r.alice, "d/a.jpg")
	if _, err := r.svc.Delete(r.dl(), r.admin(), []id.ID{a.Asset}, ""); err != nil {
		t.Fatal(err)
	}
	r.cat.afterBegin = func() error {
		rows, err := r.cat.Incomplete(nil, r.dl())
		if err != nil || len(rows) != 1 {
			t.Fatalf("incomplete %v %v", rows, err)
		}
		var p trash.RestorePayload
		if err := jsonUnmarshal(rows[0].Payload, &p); err != nil {
			t.Fatal(err)
		}
		m := p.Moves[0]
		src, dst := trashPath(t, m), mediaPath(t, m.RestoredPath)
		if _, err := r.fx.Gen.Trash.MoveNoReplace(r.fx.Repo, src, dst); err != nil {
			t.Fatal(err)
		}
		return errCrash
	}
	if _, err := r.svc.Restore(r.dl(), r.admin(), []id.ID{a.Asset}, ""); !errors.Is(err, errCrash) {
		t.Fatalf("the crash: %v", err)
	}
	if err := r.svc.Recover(r.dl()); err != nil {
		t.Fatal(err)
	}
	if e := r.entry(a.Entry); e.state != asset.EntryPresent || e.path != "d/a.jpg" {
		t.Fatalf("entry %+v", e)
	}
	if r.infoRecords() != 0 || len(r.trashFiles()) != 0 {
		t.Fatalf("records %d trash %v", r.infoRecords(), r.trashFiles())
	}
	if n := r.cat.count("restore_assets", "recovered"); n != 1 {
		t.Fatalf("recovered audit rows: %d", n)
	}
}
