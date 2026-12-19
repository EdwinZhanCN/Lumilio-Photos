package ops_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/repofstest"
	"lumilio.dev/server/internal/trash"
	"lumilio.dev/server/internal/trash/ops"
)

var errCrash = errors.New("simulated crash")

func jsonUnmarshal(data []byte, v any) error { return json.Unmarshal(data, v) }

func rejection(t *testing.T, err error, reason string) *trash.Rejection {
	t.Helper()
	var r *trash.Rejection
	if !errors.As(err, &r) || r.Reason != reason {
		t.Fatalf("want a rejection %q, got %v", reason, err)
	}
	return r
}

func TestDeleteMovesTheFilesIntoTheTrashAndCommitsThem(t *testing.T) {
	r := newRig(t)
	a, b := r.photo(r.alice, "d/a.jpg"), r.photo(r.alice, "d/b.jpg")
	got, err := r.svc.Delete(r.dl(), r.admin(), []id.ID{a.Asset, b.Asset, a.Asset}, "key-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Assets != 2 || got.Files != 2 || got.Bytes != 2000 || len(got.Repositories) != 1 {
		t.Fatalf("result %+v", got)
	}
	if r.exists("d/a.jpg") || r.exists("d/b.jpg") {
		t.Fatal("the originals are still in place")
	}
	if names := r.trashFiles(); len(names) != 2 || r.infoRecords() != 2 {
		t.Fatalf("trash files %v, records %d", names, r.infoRecords())
	}
	for _, in := range []struct{ eid id.ID }{{a.Entry}, {b.Entry}} {
		if e := r.entry(in.eid); e.state != asset.EntryTrashed || e.trashID.IsZero() {
			t.Fatalf("entry %+v", e)
		}
	}
	if n := r.cat.journalsWhere(func(j trash.OperationRow) bool { return j.Status == trash.StatusCompleted && j.RequestID == "key-1" }); n != 1 {
		t.Fatalf("completed journal rows: %d", n)
	}
	if n := r.cat.retained(false); n != 2 {
		t.Fatalf("retention rows: %d", n)
	}
	if n := r.cat.count("trash_assets", "succeeded"); n != 1 {
		t.Fatalf("audit rows: %d", n)
	}
}

// Deleting what is already in the trash changes nothing (trash-assets-operation
// E12 on completed: no journal, no file).
func TestDeleteOfTrashedAssetsChangesNothing(t *testing.T) {
	r := newRig(t)
	a := r.photo(r.alice, "d/a.jpg")
	if _, err := r.svc.Delete(r.dl(), r.admin(), []id.ID{a.Asset}, "k1"); err != nil {
		t.Fatal(err)
	}
	got, err := r.svc.Delete(r.dl(), r.admin(), []id.ID{a.Asset}, "k1")
	if err != nil || got.Files != 0 || got.Operation != "" {
		t.Fatalf("again: %+v %v", got, err)
	}
	if n := len(r.cat.journals); n != 1 {
		t.Fatalf("a second journal began: %d", n)
	}
}

// INV-26: a whole plan or one refusal, with the catalog and the disk unchanged.
func TestDeleteRefusesTheWholeRequestWhenOneFileChanged(t *testing.T) {
	r := newRig(t)
	a, b := r.photo(r.alice, "d/a.jpg"), r.photo(r.alice, "d/b.jpg")
	later := fixtureMtime.Add(1e9)
	if err := os.Chtimes(filepath.Join(r.fx.Dir, "d", "b.jpg"), later, later); err != nil {
		t.Fatal(err)
	}
	_, err := r.svc.Delete(r.dl(), r.admin(), []id.ID{a.Asset, b.Asset}, "")
	rej := rejection(t, err, trash.ReasonFileChanged)
	if rej.Path != "d/b.jpg" || len(rej.Actions()) != 1 || rej.Actions()[0] != "rescan" {
		t.Fatalf("rejection %+v", rej)
	}
	if !r.exists("d/a.jpg") || !r.exists("d/b.jpg") || len(r.trashFiles()) != 0 || r.infoRecords() != 0 {
		t.Fatal("a file moved")
	}
	if n := len(r.cat.journals); n != 0 {
		t.Fatalf("a journal began: %d", n)
	}
	if e := r.entry(a.Entry); e.state != asset.EntryPresent {
		t.Fatalf("entry %+v", e)
	}
}

func TestDeleteOfAnAssetWithNoFileIsAMissingAssetRejection(t *testing.T) {
	r := newRig(t)
	a := r.photo(r.alice, "d/a.jpg")
	r.setMissing(a.Entry)
	_, err := r.svc.Delete(r.dl(), r.admin(), []id.ID{a.Asset}, "")
	rejection(t, err, trash.ReasonAssetMissing)
}

func TestDeleteAuthorizesEveryAssetBeforeAnySideEffect(t *testing.T) {
	r := newRig(t)
	own, other := r.photo(r.bob, "d/own.jpg"), r.photo(r.alice, "d/other.jpg")
	_, err := r.svc.Delete(r.dl(), r.bobCaller(), []id.ID{own.Asset, other.Asset}, "")
	var refusal problem.Refusal
	if !errors.As(err, &refusal) || refusal.Code != problem.AuthPermissionDenied {
		t.Fatalf("another user's Asset: %v", err)
	}
	if !r.exists("d/own.jpg") {
		t.Fatal("the permitted file moved")
	}
	_, err = r.svc.Delete(r.dl(), trash.Caller{}, []id.ID{own.Asset}, "")
	if !errors.As(err, &refusal) || refusal.Code != problem.AuthAuthenticationRequired {
		t.Fatalf("nobody: %v", err)
	}
	_, err = r.svc.Delete(r.dl(), r.admin(), []id.ID{id.Nth(999999)}, "")
	if !errors.As(err, &refusal) || refusal.Code != problem.AboutNotFound {
		t.Fatalf("unknown: %v", err)
	}
	// An administrator trashes another user's Asset, in that owner's own scope.
	if _, err := r.svc.Delete(r.dl(), r.admin(), []id.ID{own.Asset}, ""); err != nil {
		t.Fatal(err)
	}
}

// A move that fails part-way is put back (E3): the file that moved is at its
// original path again, the record is gone, the journal is rolled back and the
// request answers move_failed.
func TestAFailedMoveIsRolledBack(t *testing.T) {
	failSecond := func(root *os.Root, from, to string) error {
		if strings.Contains(to, "b.jpg") {
			return errors.New("injected link failure")
		}
		return root.Link(from, to)
	}
	r := newRig(t, repofstest.WithLink(failSecond), repofstest.WithRenameNoReplace(func(_ *os.File, _ string, _ *os.File, to string) error {
		return errors.New("injected rename failure")
	}))
	a, b := r.photo(r.alice, "d/a.jpg"), r.photo(r.alice, "d/b.jpg")
	_, err := r.svc.Delete(r.dl(), r.admin(), []id.ID{a.Asset, b.Asset}, "k")
	rej := rejection(t, err, trash.ReasonMoveFailed)
	if rej.Path != "d/b.jpg" {
		t.Fatalf("rejection %+v", rej)
	}
	if !r.exists("d/a.jpg") || !r.exists("d/b.jpg") || len(r.trashFiles()) != 0 || r.infoRecords() != 0 {
		t.Fatalf("not rolled back: files %v records %d", r.trashFiles(), r.infoRecords())
	}
	if n := r.cat.journalsWhere(func(j trash.OperationRow) bool {
		return j.Status == trash.StatusRolledBack && j.Phase == trash.PhaseFailed
	}); n != 1 {
		t.Fatalf("rolled back journals: %d", n)
	}
	if n := r.cat.count("trash_assets", "failed"); n != 1 {
		t.Fatalf("failed audit rows: %d", n)
	}
	if e := r.entry(a.Entry); e.state != asset.EntryPresent {
		t.Fatalf("entry %+v", e)
	}
}

// E4: a file that cannot go back because its original path was retaken stays in
// the trash and is committed trashed with the failure.
func TestAFileThatCannotGoBackStaysTrashed(t *testing.T) {
	var r *rig
	failSecond := func(root *os.Root, from, to string) error {
		if strings.Contains(to, "b.jpg") {
			// The user retakes the first file's original path before the rollback.
			if err := os.WriteFile(filepath.Join(r.fx.Dir, "d", "a.jpg"), []byte("new"), 0o644); err != nil {
				t.Fatal(err)
			}
			return errors.New("injected link failure")
		}
		return root.Link(from, to)
	}
	r = newRig(t, repofstest.WithLink(failSecond), repofstest.WithRenameNoReplace(func(_ *os.File, _ string, _ *os.File, _ string) error {
		return errors.New("injected rename failure")
	}))
	a, b := r.photo(r.alice, "d/a.jpg"), r.photo(r.alice, "d/b.jpg")
	_, err := r.svc.Delete(r.dl(), r.admin(), []id.ID{a.Asset, b.Asset}, "k")
	rejection(t, err, trash.ReasonMoveFailed)
	if e := r.entry(a.Entry); e.state != asset.EntryTrashed {
		t.Fatalf("the kept file's entry %+v", e)
	}
	if e := r.entry(b.Entry); e.state != asset.EntryPresent {
		t.Fatalf("the other entry %+v", e)
	}
	if got, _ := os.ReadFile(filepath.Join(r.fx.Dir, "d", "a.jpg")); string(got) != "new" {
		t.Fatal("the user's file was overwritten")
	}
	if len(r.trashFiles()) != 1 {
		t.Fatalf("trash files %v", r.trashFiles())
	}
	// The kept file's retention row counts the configured retention (500).
	if !slices.Equal(r.cat.retention, []int{30}) {
		t.Fatalf("retention days of the failure: %v", r.cat.retention)
	}
}

// E8 and E10: the commit that does not go through leaves the journal running with
// the files in the trash, and the recovery pass commits them as `recovered`.
func TestACommitErrorIsRecoveredFromTheDisk(t *testing.T) {
	r := newRig(t)
	a := r.photo(r.alice, "d/a.jpg")
	r.cat.commitTrash = errors.New("writer deadline")
	if _, err := r.svc.Delete(r.dl(), r.admin(), []id.ID{a.Asset}, "k"); err == nil || !strings.Contains(err.Error(), "writer deadline") {
		t.Fatalf("delete: %v", err)
	}
	if e := r.entry(a.Entry); e.state != asset.EntryPresent {
		t.Fatalf("entry %+v", e)
	}
	if n := r.cat.journalsWhere(func(j trash.OperationRow) bool {
		return j.Status == trash.StatusRunning && j.Phase == trash.PhaseFilesystemApplied
	}); n != 1 {
		t.Fatalf("running journals: %d", n)
	}
	if err := r.svc.Recover(r.dl()); err != nil {
		t.Fatal(err)
	}
	if e := r.entry(a.Entry); e.state != asset.EntryTrashed {
		t.Fatalf("entry after recovery %+v", e)
	}
	if n := r.cat.count("trash_assets", "recovered"); n != 1 {
		t.Fatalf("recovered audit rows: %d", n)
	}
	// The run's commit and the recovery's both carry the retention (500).
	if !slices.Equal(r.cat.retention, []int{30, 30}) {
		t.Fatalf("retention days of the commits: %v", r.cat.retention)
	}
}

// E10 per move: the disk decides. One file moved (its record and its file are in
// the trash), one did not (a record only): the first is committed trashed, the
// record of the second is removed, and the journal completes.
func TestRecoveryDecidesEachMoveFromTheDisk(t *testing.T) {
	r := newRig(t)
	a, b := r.photo(r.alice, "d/a.jpg"), r.photo(r.alice, "d/b.jpg")
	var crashed bool
	r.cat.afterBegin = func() error {
		// The process dies between the journal and the first move: nothing moved
		// for b; a is moved by hand as the step would have.
		if crashed {
			return nil
		}
		crashed = true
		rows, err := r.cat.Incomplete(nil, r.dl())
		if err != nil || len(rows) != 1 {
			t.Fatalf("incomplete %v %v", rows, err)
		}
		var p trash.TrashPayload
		if err := jsonUnmarshal(rows[0].Payload, &p); err != nil {
			t.Fatal(err)
		}
		for i, m := range p.Moves {
			h := r.fx.Repo
			if err := r.fx.Gen.Trash.MakeTrashDir(h, m.TrashID); err != nil {
				t.Fatal(err)
			}
			rec := repofs.TrashRecord{TrashID: m.TrashID, RepositoryID: m.RepositoryID, OriginalPath: m.Path, AssetID: m.AssetID,
				HashAlgorithm: m.HashAlgorithm, ContentHash: m.ContentHash, Size: m.Size, MtimeNs: m.MtimeNS, DeletedAt: p.DeletedAt, Actor: "web:user"}
			if err := r.fx.Gen.Trash.WriteInfo(h, rec); err != nil {
				t.Fatal(err)
			}
			if i == 0 {
				src, _ := repofs.ParseMedia(m.Path)
				dst, _ := repofs.TrashFilePath(m.TrashID, m.Name())
				if _, err := r.fx.Gen.Trash.MoveNoReplace(h, src, dst); err != nil {
					t.Fatal(err)
				}
			}
		}
		return errCrash
	}
	if _, err := r.svc.Delete(r.dl(), r.admin(), []id.ID{a.Asset, b.Asset}, "crash"); !errors.Is(err, errCrash) {
		t.Fatalf("the crash: %v", err)
	}
	// A dead process holds no claim: the test's panic unwound the deferred
	// releases, as the end of the process would.
	if err := r.svc.Recover(r.dl()); err != nil {
		t.Fatal(err)
	}
	first, second := r.entry(a.Entry), r.entry(b.Entry)
	if first.state != asset.EntryTrashed || second.state != asset.EntryPresent {
		t.Fatalf("entries %v %v", first.state, second.state)
	}
	if r.infoRecords() != 1 || len(r.trashFiles()) != 1 || !r.exists("d/b.jpg") {
		t.Fatalf("records %d trash %v", r.infoRecords(), r.trashFiles())
	}
	if n := r.cat.journalsWhere(func(j trash.OperationRow) bool { return j.Status == trash.StatusCompleted }); n != 1 {
		t.Fatalf("completed journals: %d", n)
	}
	// Recovery is idempotent: a second pass finds nothing running.
	if err := r.svc.Recover(r.dl()); err != nil {
		t.Fatal(err)
	}
}

// The scope of a Delete is the owner's: Everyone is never spent by it.
func TestDeleteReadsEachAssetInItsOwnersScope(t *testing.T) {
	r := newRig(t)
	a, b := r.photo(r.alice, "d/a.jpg"), r.photo(r.bob, "d/b.jpg")
	sel, err := r.svc.Authorize(r.dl(), r.admin(), []id.ID{a.Asset, b.Asset})
	if err != nil {
		t.Fatal(err)
	}
	if len(sel.IDs) != 2 {
		t.Fatalf("selection %v", sel.IDs)
	}
	if _, err := r.svc.DeleteSelected(r.dl(), ops.Foreground, sel, ops.MetaOf(r.admin(), "")); err != nil {
		t.Fatal(err)
	}
	if e := r.entry(b.Entry); e.state != asset.EntryTrashed {
		t.Fatalf("bob's entry %+v", e)
	}
	if want := []owner.Scope{owner.Of(r.alice), owner.Of(r.bob)}; !slices.Equal(r.cat.factScopes, want) {
		t.Fatalf("scopes of the reads: %v", r.cat.factScopes)
	}
	if !slices.Equal(r.cat.retention, []int{30}) {
		t.Fatalf("retention days of the commit: %v", r.cat.retention)
	}
}
