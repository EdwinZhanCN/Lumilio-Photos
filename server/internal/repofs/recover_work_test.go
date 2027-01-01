package repofs_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/repofstest"
)

var workNow = time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)

func recoverInput(f *repofstest.Fixture, pending ...id.ID) repofs.WorkRecovery {
	return repofs.WorkRecovery{Now: workNow, Pending: func(s id.ID) bool {
		for _, p := range pending {
			if p == s {
				return true
			}
		}
		return false
	}}
}

func recoveryReceipts(t *testing.T, f *repofstest.Fixture) []repofs.Receipt {
	t.Helper()
	rcs, unreadable, err := f.Gen.Lifecycle.ListReceipts(f.Repo)
	if err != nil || len(unreadable) != 0 {
		t.Fatalf("%v %v", err, unreadable)
	}
	return rcs
}

func TestRecoverWorkWritesNoReceiptWhenNothingIsNew(t *testing.T) {
	f := repofstest.New(t, "", "")
	// no work/ at all
	if err := os.RemoveAll(filepath.Join(f.Dir, ".lumilio/work")); err != nil {
		t.Fatal(err)
	}
	got, err := f.Gen.Lifecycle.RecoverWork(f.Repo, recoverInput(f))
	if err != nil || got.ReceiptID != "" || got.Listed != 0 || got.Finished != 0 ||
		!reflect.DeepEqual(got.Repaired, []string{".lumilio/work", ".lumilio/work/uploads", ".lumilio/work/tmp"}) {
		t.Fatalf("%+v %v", got, err)
	}
	// work/ holding only a kept session
	sess := id.Nth(300)
	f.Write(t, ".lumilio/work/uploads/"+sess.String()+"/a.part", "a", 0o600)
	before := repofstest.Snapshot(t, f.Dir)
	got, err = f.Gen.Lifecycle.RecoverWork(f.Repo, recoverInput(f, sess))
	if err != nil || !reflect.DeepEqual(got, repofs.WorkRecovered{}) {
		t.Fatalf("%+v %v", got, err)
	}
	if !reflect.DeepEqual(before, repofstest.Snapshot(t, f.Dir)) {
		t.Error("a call with nothing new changed the tree")
	}
	if _, err := os.Lstat(filepath.Join(f.Dir, ".lumilio/quarantine/recovery")); err == nil {
		t.Error("a recovery directory was created")
	}
}

func TestRecoverWorkKeepsPendingAndManifestSessions(t *testing.T) {
	f := repofstest.New(t, "", "")
	pending, withManifest, dead := id.Nth(310), id.Nth(311), id.Nth(312)
	f.Write(t, ".lumilio/work/uploads/"+pending.String()+"/a.part", "p", 0o600)
	f.Write(t, ".lumilio/work/uploads/"+withManifest.String()+"/session.json", "{}", 0o600)
	f.Write(t, ".lumilio/work/uploads/"+withManifest.String()+"/b.part", "m", 0o600)
	f.Write(t, ".lumilio/work/uploads/"+dead.String()+"/c.part", "dead", 0o600)
	f.Write(t, ".lumilio/work/tmp/"+id.Nth(313).String(), "tmp", 0o600)
	f.Write(t, ".lumilio/work/loose.bin", "loose", 0o600)
	f.Write(t, ".lumilio/quarantine/uploads/"+id.Nth(314).String()+"/q.part", "q", 0o600)

	got, err := f.Gen.Lifecycle.RecoverWork(f.Repo, recoverInput(f, pending))
	if err != nil {
		t.Fatal(err)
	}
	if got.ReceiptID == "" || got.Listed != 3 || got.Finished != 0 {
		t.Fatalf("%+v", got)
	}
	snap := repofstest.Snapshot(t, f.Dir)
	for _, kept := range []string{
		".lumilio/work/uploads/" + pending.String() + "/a.part",
		".lumilio/work/uploads/" + withManifest.String() + "/session.json",
		".lumilio/work/uploads/" + withManifest.String() + "/b.part",
		".lumilio/quarantine/uploads/" + id.Nth(314).String() + "/q.part",
	} {
		if _, ok := snap[kept]; !ok {
			t.Errorf("%s did not stay", kept)
		}
	}
	rid := got.ReceiptID
	moved := map[string]string{
		".lumilio/work/uploads/" + dead.String() + "/c.part": "dead",
		".lumilio/work/tmp/" + id.Nth(313).String():          "tmp",
		".lumilio/work/loose.bin":                            "loose",
	}
	for from, content := range moved {
		to := ".lumilio/quarantine/recovery/" + rid + "/" + strings.TrimPrefix(from, ".lumilio/")
		if _, ok := snap[from]; ok || snap[to].Content != content {
			t.Errorf("%s was not moved to %s", from, to)
		}
	}
	if _, ok := snap[".lumilio/work/uploads/"+dead.String()]; ok {
		t.Error("the emptied session directory stayed")
	}
	if snap[".lumilio/quarantine/recovery/"+rid].Mode.Perm() != set(0o700) {
		t.Errorf("recovery directory mode %v", snap[".lumilio/quarantine/recovery/"+rid].Mode)
	}

	// the receipt bytes (contract 9.1)
	raw, err := os.ReadFile(filepath.Join(f.Dir, ".lumilio/quarantine/recovery", rid+".json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{`"event": "startup"`, `"actor": "system"`, `"recorded_at": "2026-12-10T08:00:00Z"`} {
		if !strings.Contains(string(raw), s) {
			t.Errorf("receipt lacks %s:\n%s", s, raw)
		}
	}
	if strings.Contains(string(raw), "request_id") || strings.Contains(string(raw), "items_truncated") {
		t.Errorf("receipt has a field it must omit:\n%s", raw)
	}
	rcs := recoveryReceipts(t, f)
	if len(rcs) != 1 {
		t.Fatalf("%d receipts", len(rcs))
	}
	rc := rcs[0]
	zero := repofs.Summary{}
	if rc.Format != 1 || rc.Event != repofs.EventStartup || rc.Actor != "system" || rc.RepositoryID != f.Repo.ID.String() ||
		rc.SourceRepositoryID != f.Repo.ID.String() || rc.Trash != zero || rc.AssetSidecars != zero || rc.Logs != zero || rc.Derived != zero || len(rc.Items) != 3 {
		t.Fatalf("%+v", rc)
	}
	for _, it := range rc.Items {
		wantClass := repofs.ClassItemStaging
		if strings.HasPrefix(it.Path, ".lumilio/work/tmp/") {
			wantClass = repofs.ClassItemTemp
		}
		if it.Class != wantClass || it.Disposition != repofs.DispMoved || it.ItemID != repofs.RecoveryItemID(rid, it.Path) ||
			it.MovedTo != ".lumilio/quarantine/recovery/"+rid+"/"+strings.TrimPrefix(it.Path, ".lumilio/") || it.Size != int64(len(moved[it.Path])) {
			t.Errorf("item %+v", it)
		}
	}
	// a second call has nothing new
	again, err := f.Gen.Lifecycle.RecoverWork(f.Repo, recoverInput(f, pending))
	if err != nil || !reflect.DeepEqual(again, repofs.WorkRecovered{}) {
		t.Fatalf("%+v %v", again, err)
	}
}

func TestRecoverWorkRefusesNoPending(t *testing.T) {
	f := repofstest.New(t, "", "")
	f.Write(t, ".lumilio/work/loose.bin", "x", 0o600)
	before := repofstest.Snapshot(t, f.Dir)
	in := recoverInput(f)
	in.Pending = nil
	if _, err := f.Gen.Lifecycle.RecoverWork(f.Repo, in); !errors.Is(err, repofs.ErrWorkRecovery) {
		t.Fatalf("%v", err)
	}
	if !reflect.DeepEqual(before, repofstest.Snapshot(t, f.Dir)) {
		t.Error("a refused call changed the tree")
	}
}

func TestRecoverWorkFinishesAfterACrashFollowingTheReceipt(t *testing.T) {
	f := repofstest.New(t, "", "")
	f.Write(t, ".lumilio/work/a.bin", "A", 0o600)
	f.Write(t, ".lumilio/work/b.bin", "B", 0o600)
	first, err := f.Gen.Lifecycle.RecoverWork(f.Repo, recoverInput(f))
	if err != nil || first.Listed != 2 {
		t.Fatalf("%+v %v", first, err)
	}
	// the crash: the receipt is down, the moves are not
	for _, n := range []string{"a.bin", "b.bin"} {
		from := filepath.Join(f.Dir, ".lumilio/quarantine/recovery", first.ReceiptID, "work", n)
		if err := os.Rename(from, filepath.Join(f.Dir, ".lumilio/work", n)); err != nil {
			t.Fatal(err)
		}
	}
	f.Write(t, ".lumilio/work/c.bin", "C", 0o600) // and a file the receipt never saw
	got, err := f.Gen.Lifecycle.RecoverWork(f.Repo, repofs.WorkRecovery{Now: workNow.Add(time.Hour), Pending: func(id.ID) bool { return false }})
	if err != nil {
		t.Fatal(err)
	}
	if got.Finished != 2 || got.Listed != 1 || got.ReceiptID == "" || got.ReceiptID == first.ReceiptID {
		t.Fatalf("%+v", got)
	}
	snap := repofstest.Snapshot(t, f.Dir)
	for n, c := range map[string]string{"a.bin": "A", "b.bin": "B"} {
		if _, ok := snap[".lumilio/work/"+n]; ok || snap[".lumilio/quarantine/recovery/"+first.ReceiptID+"/work/"+n].Content != c {
			t.Errorf("%s was not finished under the first receipt", n)
		}
	}
	if snap[".lumilio/quarantine/recovery/"+got.ReceiptID+"/work/c.bin"].Content != "C" {
		t.Error("the new file did not move under the new receipt")
	}
	rcs := recoveryReceipts(t, f)
	if len(rcs) != 2 || len(rcs[1].Items) != 1 || rcs[1].Items[0].Path != ".lumilio/work/c.bin" {
		t.Errorf("the new receipt lists only the new file: %+v", rcs)
	}
}

func TestRecoverWorkFinishesAMoveCutBetweenLinkAndUnlink(t *testing.T) {
	f := repofstest.New(t, "", "")
	f.Write(t, ".lumilio/work/a.bin", "A", 0o600)
	first, err := f.Gen.Lifecycle.RecoverWork(f.Repo, recoverInput(f))
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(f.Dir, ".lumilio/quarantine/recovery", first.ReceiptID, "work/a.bin")
	if err := os.Link(dst, filepath.Join(f.Dir, ".lumilio/work/a.bin")); err != nil { // both names, one file
		t.Fatal(err)
	}
	got, err := f.Gen.Lifecycle.RecoverWork(f.Repo, recoverInput(f))
	if err != nil || got.Finished != 1 || got.ReceiptID != "" {
		t.Fatalf("%+v %v", got, err)
	}
	snap := repofstest.Snapshot(t, f.Dir)
	if _, ok := snap[".lumilio/work/a.bin"]; ok {
		t.Error("the source link stayed")
	}
	if snap[".lumilio/quarantine/recovery/"+first.ReceiptID+"/work/a.bin"].Content != "A" {
		t.Error("the destination was lost")
	}
}

func TestRecoverWorkLaterReceiptReplacesEarlierPlan(t *testing.T) {
	f := repofstest.New(t, "", "")
	f.Write(t, ".lumilio/work/a.bin", "A", 0o600)
	mk := func(n int, at time.Time) repofs.Receipt {
		rid := id.Nth(uint64(320 + n))
		return repofs.Receipt{Format: 1, ReceiptID: rid.String(), Event: repofs.EventStartup, RecordedAt: at, Actor: "system",
			SourceRepositoryID: f.Repo.ID.String(), RepositoryID: f.Repo.ID.String(),
			Items: []repofs.RecoveryItem{{ItemID: repofs.RecoveryItemID(rid.String(), ".lumilio/work/a.bin"), Class: repofs.ClassItemStaging,
				Path: ".lumilio/work/a.bin", Disposition: repofs.DispMoved, MovedTo: ".lumilio/quarantine/recovery/" + rid.String() + "/work/a.bin"}}}
	}
	for _, rc := range []repofs.Receipt{mk(2, workNow), mk(1, workNow.Add(-time.Hour))} {
		if err := f.Gen.Lifecycle.WriteReceipt(f.Repo, rc); err != nil {
			t.Fatal(err)
		}
	}
	got, err := f.Gen.Lifecycle.RecoverWork(f.Repo, recoverInput(f))
	if err != nil || got.Finished != 1 || got.ReceiptID != "" {
		t.Fatalf("%+v %v", got, err)
	}
	snap := repofstest.Snapshot(t, f.Dir)
	if snap[".lumilio/quarantine/recovery/"+id.Nth(322).String()+"/work/a.bin"].Content != "A" {
		t.Errorf("the later receipt's plan was not taken: %v", repofstest.Names(snap))
	}
	if _, ok := snap[".lumilio/quarantine/recovery/"+id.Nth(321).String()+"/work/a.bin"]; ok {
		t.Error("the earlier plan was taken")
	}
}

func TestRecoverWorkRefusesAnUnlistableEntryBeforeAnyWrite(t *testing.T) {
	cases := map[string]func(t *testing.T, f *repofstest.Fixture){
		"symlink": func(t *testing.T, f *repofstest.Fixture) {
			if err := os.Symlink("a.bin", filepath.Join(f.Dir, ".lumilio/work/tmp/link")); err != nil {
				t.Fatal(err)
			}
		},
	}
	if runtime.GOOS != "windows" { // no file there can have such a name
		cases["not portable"] = func(t *testing.T, f *repofstest.Fixture) {
			f.Write(t, `.lumilio/work/tmp/back\slash`, "x", 0o600)
		}
	}
	for name, plant := range cases {
		t.Run(name, func(t *testing.T) {
			f := repofstest.New(t, "", "")
			f.Write(t, ".lumilio/work/a.bin", "A", 0o600)
			f.Write(t, ".lumilio/work/tmp/keep", "k", 0o600)
			plant(t, f)
			before := repofstest.Snapshot(t, f.Dir)
			if _, err := f.Gen.Lifecycle.RecoverWork(f.Repo, recoverInput(f)); !errors.Is(err, repofs.ErrWorkRecovery) {
				t.Fatalf("%v", err)
			}
			if !reflect.DeepEqual(before, repofstest.Snapshot(t, f.Dir)) {
				t.Error("a refused call wrote or moved something")
			}
		})
	}
}

func TestRecoverWorkListsAtMostTheLimitAndMovesAll(t *testing.T) {
	f := repofstest.New(t, "", "")
	n := repofs.RecoveryItemLimit + 3
	for i := 0; i < n; i++ {
		f.Write(t, fmt.Sprintf(".lumilio/work/tmp/f%05d", i), "x", 0o600)
	}
	got, err := f.Gen.Lifecycle.RecoverWork(f.Repo, recoverInput(f))
	if err != nil || got.Listed != n {
		t.Fatalf("%+v %v", got, err)
	}
	rcs := recoveryReceipts(t, f)
	if len(rcs) != 1 || len(rcs[0].Items) != repofs.RecoveryItemLimit || rcs[0].ItemsTruncated != 3 {
		t.Fatalf("items %d truncated %d", len(rcs[0].Items), rcs[0].ItemsTruncated)
	}
	left, _ := os.ReadDir(filepath.Join(f.Dir, ".lumilio/work/tmp"))
	if len(left) != 0 {
		t.Errorf("%d files stayed", len(left))
	}
}

func TestRecoverWorkRepairsMissingEntries(t *testing.T) {
	f := repofstest.New(t, "", "")
	if err := os.Remove(filepath.Join(f.Dir, ".lumilio/cache/CACHEDIR.TAG")); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(f.Dir, ".lumilio/work/tmp")); err != nil {
		t.Fatal(err)
	}
	got, err := f.Gen.Lifecycle.RecoverWork(f.Repo, recoverInput(f))
	if err != nil || !reflect.DeepEqual(got.Repaired, []string{".lumilio/work/tmp", ".lumilio/cache/CACHEDIR.TAG"}) {
		t.Fatalf("%+v %v", got, err)
	}
	for _, p := range []string{".lumilio/work/tmp", ".lumilio/cache/CACHEDIR.TAG"} {
		if _, err := os.Lstat(filepath.Join(f.Dir, p)); err != nil {
			t.Errorf("%s not created: %v", p, err)
		}
	}
	again, err := f.Gen.Lifecycle.RecoverWork(f.Repo, recoverInput(f))
	if err != nil || len(again.Repaired) != 0 {
		t.Fatalf("%+v %v", again, err)
	}
}

func TestRecoverWorkRefusesUnrepairableTreeBeforeWriting(t *testing.T) {
	cases := map[string]func(t *testing.T, f *repofstest.Fixture){
		"wrong kind": func(t *testing.T, f *repofstest.Fixture) {
			p := filepath.Join(f.Dir, ".lumilio/cache/CACHEDIR.TAG")
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(p, 0o755); err != nil {
				t.Fatal(err)
			}
		},
		"symlinked work": func(t *testing.T, f *repofstest.Fixture) {
			p := filepath.Join(f.Dir, ".lumilio/work")
			if err := os.RemoveAll(p); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(f.Dir, "inbox"), p); err != nil {
				t.Fatal(err)
			}
		},
		"symlinked work/tmp": func(t *testing.T, f *repofstest.Fixture) {
			p := filepath.Join(f.Dir, ".lumilio/work/tmp")
			if err := os.RemoveAll(p); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(f.Dir, "inbox"), p); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			f := repofstest.New(t, "", "")
			f.Write(t, "inbox/a.jpg", "orig", 0o644)
			f.Write(t, ".lumilio/work/loose.bin", "loose", 0o600)
			mutate(t, f)
			// a missing entry that a repair would create
			if err := os.RemoveAll(filepath.Join(f.Dir, ".lumilio/work/uploads")); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			before := repofstest.Snapshot(t, f.Dir)
			_, err := f.Gen.Lifecycle.RecoverWork(f.Repo, recoverInput(f))
			if !errors.Is(err, repofs.ErrTreeUnrepairable) {
				t.Fatalf("got %v", err)
			}
			if !reflect.DeepEqual(before, repofstest.Snapshot(t, f.Dir)) {
				t.Error("a refused call wrote")
			}
		})
	}
}

func TestRecoverWorkRefusesSymlinkedQuarantineBeforeWriting(t *testing.T) {
	cases := map[string]func(t *testing.T, f *repofstest.Fixture){
		"symlinked quarantine": func(t *testing.T, f *repofstest.Fixture) {
			p := filepath.Join(f.Dir, ".lumilio/quarantine")
			if err := os.RemoveAll(p); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(f.Dir, "inbox"), p); err != nil {
				t.Fatal(err)
			}
		},
		"symlinked quarantine/recovery": func(t *testing.T, f *repofstest.Fixture) {
			p := filepath.Join(f.Dir, ".lumilio/quarantine/recovery")
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(f.Dir, "inbox"), p); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			f := repofstest.New(t, "", "")
			f.Write(t, "inbox/a.jpg", "orig", 0o644)
			f.Write(t, ".lumilio/work/loose.bin", "loose", 0o600)
			mutate(t, f)
			// a missing entry that a repair would create
			if err := os.RemoveAll(filepath.Join(f.Dir, ".lumilio/work/uploads")); err != nil {
				t.Fatal(err)
			}
			before := repofstest.Snapshot(t, f.Dir)
			_, err := f.Gen.Lifecycle.RecoverWork(f.Repo, recoverInput(f))
			if !errors.Is(err, repofs.ErrEntryUnsupported) {
				t.Fatalf("got %v", err)
			}
			if !reflect.DeepEqual(before, repofstest.Snapshot(t, f.Dir)) {
				t.Error("a refused call wrote")
			}
		})
	}
}

func TestPrivateWalksRefuseSymlinkedDirectories(t *testing.T) {
	sess := id.Nth(330)
	calls := []struct {
		name, target string // target: the directory the call lists
		do           func(f *repofstest.Fixture) error
	}{
		{"PlanPreservation", ".lumilio/quarantine/recovery", func(f *repofstest.Fixture) error {
			_, err := f.Gen.Lifecycle.PlanPreservation(f.Repo, planInput(f, repofs.EventOpen))
			return err
		}},
		{"ListReceipts", ".lumilio/quarantine/recovery", func(f *repofstest.Fixture) error {
			_, _, err := f.Gen.Lifecycle.ListReceipts(f.Repo)
			return err
		}},
		{"ArtifactFS.List", ".lumilio/cache/artifacts", func(f *repofstest.Fixture) error {
			_, err := f.Gen.Artifacts.List(f.Repo)
			return err
		}},
		{"TrashFS.ListInfo", ".lumilio/trash/info", func(f *repofstest.Fixture) error {
			_, _, err := f.Gen.Trash.ListInfo(f.Repo)
			return err
		}},
		{"UploadFS.Quarantine", ".lumilio/work/uploads/" + sess.String(), func(f *repofstest.Fixture) error {
			return f.Gen.Upload.Quarantine(f.Repo, adm(f), sess)
		}},
	}
	for _, c := range calls {
		for _, link := range []string{".lumilio", ".lumilio/work", ".lumilio/cache", ".lumilio/trash", ".lumilio/quarantine"} {
			if c.target != link && !strings.HasPrefix(c.target, link+"/") {
				continue
			}
			t.Run(c.name+" through "+link, func(t *testing.T) {
				f := repofstest.New(t, "", "")
				f.Write(t, "inbox/a.jpg", "orig", 0o644)
				if err := os.MkdirAll(filepath.Join(f.Dir, c.target), 0o755); err != nil {
					t.Fatal(err)
				}
				f.Write(t, c.target+"/x", "x", 0o600)
				linkPath := filepath.Join(f.Dir, link)
				moved := linkPath + ".real"
				if err := os.Rename(linkPath, moved); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(moved, linkPath); err != nil {
					t.Fatal(err)
				}
				before := repofstest.Snapshot(t, f.Dir)
				if err := c.do(f); !errors.Is(err, repofs.ErrEntryUnsupported) {
					t.Fatalf("got %v", err)
				}
				if !reflect.DeepEqual(before, repofstest.Snapshot(t, f.Dir)) {
					t.Error("a refused call wrote")
				}
			})
		}
	}
}

func TestPrivateWritesReturnDirectoryFsyncErrors(t *testing.T) {
	boom := errors.New("fsync failed")
	failing := repofstest.WithSyncDirectory(func(*os.File) error { return boom })
	t.Run("WriteReceipt (atomicWrite)", func(t *testing.T) {
		f := repofstest.New(t, "", "", failing)
		rc := repofs.Receipt{ReceiptID: id.Nth(340).String(), Event: repofs.EventStartup, RecordedAt: workNow,
			SourceRepositoryID: f.Repo.ID.String(), RepositoryID: f.Repo.ID.String()}
		if err := f.Gen.Lifecycle.WriteReceipt(f.Repo, rc); !errors.Is(err, boom) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("PublishStudio (publishImmutable)", func(t *testing.T) {
		f := repofstest.New(t, "", "", failing)
		if err := f.Gen.Lifecycle.PublishStudio(f.Repo, id.Nth(341), []byte("{}")); !errors.Is(err, boom) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("DropDuplicateLink", func(t *testing.T) {
		var failNow bool
		f := repofstest.New(t, "", "", repofstest.WithSyncDirectory(func(*os.File) error {
			if failNow {
				return boom
			}
			return nil
		}))
		tid := id.Nth(344)
		f.Write(t, "inbox/a.jpg", "A", 0o600)
		if err := f.Gen.Trash.MakeTrashDir(f.Repo, tid); err != nil {
			t.Fatal(err)
		}
		if err := os.Link(filepath.Join(f.Dir, "inbox/a.jpg"), filepath.Join(f.Dir, ".lumilio/trash/files/"+tid.String()+"/a.jpg")); err != nil {
			t.Fatal(err)
		}
		trashed, _ := repofs.TrashFilePath(tid, "a.jpg")
		drop := media(t, "inbox/a.jpg")
		failNow = true
		if err := f.Gen.Trash.DropDuplicateLink(f.Repo, trashed, drop); !errors.Is(err, boom) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("PublishStudio second fsync after the temp is removed", func(t *testing.T) {
		// count the directory fsyncs of a clean publish, then fail only the last
		var calls, failAt int
		seam := repofstest.WithSyncDirectory(func(*os.File) error {
			calls++
			if calls == failAt {
				return boom
			}
			return nil
		})
		f := repofstest.New(t, "", "", seam)
		calls = 0
		if err := f.Gen.Lifecycle.PublishStudio(f.Repo, id.Nth(345), []byte("{}")); err != nil {
			t.Fatal(err)
		}
		total := calls
		if total < 2 {
			t.Fatalf("a link publish fsyncs the directory %d times", total)
		}
		g := repofstest.New(t, "", "", seam)
		calls, failAt = 0, total
		if err := g.Gen.Lifecycle.PublishStudio(g.Repo, id.Nth(345), []byte("{}")); !errors.Is(err, boom) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("PublishStudio without links (publishImmutable rename)", func(t *testing.T) {
		f := repofstest.New(t, "", "", failing, repofstest.WithLink(noLinkVolume))
		if err := f.Gen.Lifecycle.PublishStudio(f.Repo, id.Nth(342), []byte("{}")); !errors.Is(err, boom) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("Commit without links (copyExclusive removes its copy)", func(t *testing.T) {
		f := repofstest.New(t, "", "", failing, repofstest.WithLink(noLinkVolume))
		sess := id.Nth(343)
		f.Write(t, ".lumilio/work/uploads/"+sess.String()+"/a.part", "A", 0o600)
		staged, err := repofs.ParseStaged(".lumilio/work/uploads/" + sess.String() + "/a.part")
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.Gen.Upload.Commit(f.Repo, adm(f), staged, media(t, "inbox/a.jpg"))
		if !errors.Is(err, boom) {
			t.Fatalf("got %v", err)
		}
		if _, err := os.Lstat(filepath.Join(f.Dir, "inbox/a.jpg")); err == nil {
			t.Error("the failed copy was left behind")
		}
	})
}
