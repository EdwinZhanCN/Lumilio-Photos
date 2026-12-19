package ops_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/trash"
	"lumilio.dev/server/internal/trash/ops"
)

// ---- amendment 035 G7: a failed unlink costs only its own entry ----

// keepFile makes the unlink of an entry's trashed file fail at the file: a
// non-empty directory takes the file's name, so the removal stops before
// anything is removed (UnlinkFileKept).
func (r *rig) keepFile(eid id.ID) {
	r.t.Helper()
	e := r.entry(eid)
	p := filepath.Join(r.fx.Dir, ".lumilio", "trash", "files", e.trashID.String(), filepath.Base(e.path))
	if err := os.Remove(p); err != nil {
		r.t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(p, "inside"), 0o755); err != nil {
		r.t.Fatal(err)
	}
}

// keepDirectory makes the unlink fail after the file: a stranger in the
// entry's trash directory keeps the directory, so the file is gone and the
// record stays (UnlinkFileGone).
func (r *rig) keepDirectory(eid id.ID) {
	r.t.Helper()
	e := r.entry(eid)
	p := filepath.Join(r.fx.Dir, ".lumilio", "trash", "files", e.trashID.String(), "stranger")
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// unlinkFailures is the failures a purge call reported, by path.
func unlinkFailures(t *testing.T, err error) map[string]*ops.UnlinkError {
	t.Helper()
	var all *ops.UnlinkFailures
	if !errors.As(err, &all) {
		t.Fatalf("want unlink failures: %v", err)
	}
	out := map[string]*ops.UnlinkError{}
	for _, e := range all.Errs {
		var u *ops.UnlinkError
		if !errors.As(e, &u) {
			t.Fatalf("not an unlink error: %v", e)
		}
		out[u.Path] = u
	}
	return out
}

// A permanent delete goes on past an unlink that failed: the entries whose
// unlink completed are purged in the call's one transaction, the failed ones
// stay trashed for a later pass, and each failure reports the state its entry
// is left in, by how far the removal went (trash-purge P5, P6; amendment 500).
func TestAFailedUnlinkCostsOnlyItsOwnEntry(t *testing.T) {
	r := newRig(t)
	a, b, c := r.photo(r.alice, "d/a.jpg"), r.photo(r.alice, "d/b.jpg"), r.photo(r.alice, "d/c.jpg")
	r.trashAll(r.admin(), a.Asset, b.Asset, c.Asset)
	r.keepFile(a.Entry)
	r.keepDirectory(b.Entry)
	sel, err := r.svc.Authorize(r.dl(), r.admin(), []id.ID{a.Asset, b.Asset, c.Asset})
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.svc.DeletePermanently(r.dl(), sel, meta())
	failed := unlinkFailures(t, err)
	if len(failed) != 2 || failed["d/a.jpg"] == nil || failed["d/b.jpg"] == nil {
		t.Fatalf("failures %v", err)
	}
	if s := failed["d/a.jpg"].State; s != trash.PurgeTrashedIntact {
		t.Errorf("the kept file's entry: %s", s)
	}
	if s := failed["d/b.jpg"].State; s != trash.PurgeUnlinkedPendingPurge {
		t.Errorf("the removed file's entry: %s", s)
	}
	if got.Entries != 1 || got.Assets != 1 || r.assetExists(c.Asset) {
		t.Fatalf("c was not purged: %+v", got)
	}
	for _, e := range []id.ID{a.Entry, b.Entry} {
		if r.entry(e).state != asset.EntryTrashed {
			t.Fatalf("a failed entry left the trash: %+v", r.entry(e))
		}
	}
	if n := r.cat.count("delete_permanently", ""); n != 1 {
		t.Fatalf("audit rows: %d", n)
	}
}

// Emptying the trash goes on past a failed unlink too.
func TestEmptyTrashGoesOnPastAFailedUnlink(t *testing.T) {
	r := newRig(t)
	a, b := r.photo(r.alice, "d/a.jpg"), r.photo(r.alice, "d/b.jpg")
	r.trashAll(r.admin(), a.Asset, b.Asset)
	r.keepFile(a.Entry)
	got, err := r.svc.EmptyTrash(r.dl(), owner.Everyone(), id.ID{}, meta())
	if failed := unlinkFailures(t, err); len(failed) != 1 || failed["d/a.jpg"] == nil {
		t.Fatalf("failures %v", err)
	}
	if got.Entries != 1 || r.assetExists(b.Asset) || !r.assetExists(a.Asset) {
		t.Fatalf("result %+v", got)
	}
}

// Expiry goes on past a failed unlink: the pass reports it and purges the rest.
func TestExpiryGoesOnPastAFailedUnlink(t *testing.T) {
	r := newRig(t)
	a, b := r.photo(r.alice, "d/a.jpg"), r.photo(r.alice, "d/b.jpg")
	r.trashAll(r.admin(), a.Asset, b.Asset)
	r.keepFile(a.Entry)
	r.clk.Advance(31 * 24 * time.Hour)
	got := r.svc.Pass(r.dl())
	if failed := unlinkFailures(t, got.Expire); len(failed) != 1 || failed["d/a.jpg"] == nil {
		t.Fatalf("failures %v", got.Expire)
	}
	if got.Expired.Entries != 1 || r.assetExists(b.Asset) || !r.assetExists(a.Asset) {
		t.Fatalf("result %+v", got.Expired)
	}
}

// ---- amendment 536, M4: the hourly cadence ----

// The loop passes at start, then at every mark of the hourly cadence counted
// from the end of the first pass. A mark that falls during a pass starts the
// next pass as soon as that one ends, and the cadence keeps its marks.
func TestAMarkDuringAPassStartsTheNextPassAtOnce(t *testing.T) {
	r := newRig(t)
	passes := wait.NewQueue[time.Time](8)
	n := 0
	svc := ops.New(ops.Config{
		Catalog: r.cat, Trash: r.fx.Gen.Trash, Scan: r.fx.Scan, Reads: r.fx.Reads, Clock: r.clk, IDs: &seqIDs{}, RetentionDays: 30,
		// The Studio half of pass_reconcile runs once a pass for the one
		// Repository. The second pass, the one of the mark at +1h, runs for
		// 90 minutes: the mark of +2h falls during it.
		Studio: func(wait.Deadline, id.ID) error {
			n++
			if !passes.TryPut(r.clk.Now()) {
				t.Error("too many passes")
			}
			if n == 2 {
				r.clk.Advance(90 * time.Minute)
			}
			return nil
		},
	})
	g := run.NewGroup(r.clk)
	g.Go("trash-maintenance", svc.RunMaintenance)
	defer func() {
		g.Stop()
		if _, err := g.Wait(r.dl()); err != nil {
			t.Fatal(err)
		}
	}()
	at := func(want time.Time) {
		t.Helper()
		got, err := passes.Take(r.dl())
		if err != nil || !got.Equal(want) {
			t.Fatalf("pass at %v (%v), want %v", got, err, want)
		}
	}
	at(epoch)
	r.clk.BlockUntil(1)
	r.clk.Advance(time.Hour)
	at(epoch.Add(time.Hour))
	// The third pass started as the second ended, at +2h30; then the loop
	// waits for the mark of +3h.
	r.clk.BlockUntil(1)
	if passes.Len() != 1 {
		t.Fatalf("passes after the mark during a pass: %d", passes.Len())
	}
	at(epoch.Add(150 * time.Minute))
	r.clk.Advance(29 * time.Minute)
	if passes.Len() != 0 {
		t.Fatal("a pass before the mark")
	}
	r.clk.Advance(time.Minute)
	r.clk.BlockUntil(1)
	if passes.Len() != 1 {
		t.Fatalf("passes at the mark of +3h: %d", passes.Len())
	}
	at(epoch.Add(3 * time.Hour))
}

// ---- review A1, A2: recovery that cannot settle a journal now ----

// The startup Recover logs a journal whose Repository is offline and leaves it
// for the next pass; it does not fail the startup. The pass reports the
// failure of its step, and settles the journal once the Repository is back.
func TestStartupRecoveryLeavesAnOfflineJournalForTheNextPass(t *testing.T) {
	r := newRig(t)
	a := r.photo(r.alice, "d/a.jpg")
	r.cat.afterBegin = func() error { return errCrash }
	if _, err := r.svc.Delete(r.dl(), r.admin(), []id.ID{a.Asset}, "crash"); !errors.Is(err, errCrash) {
		t.Fatalf("the crash: %v", err)
	}
	r.cat.afterBegin = nil
	running := func() int {
		return r.cat.journalsWhere(func(j trash.OperationRow) bool { return j.Status == trash.StatusRunning })
	}
	r.cat.setReachability(storage.ReachOffline)
	if err := r.svc.Recover(r.dl()); err != nil {
		t.Fatalf("startup recovery: %v", err)
	}
	if got := r.svc.Pass(r.dl()); got.Recover == nil || running() != 1 {
		t.Fatalf("the pass's recovery step: %v, running %d", got.Recover, running())
	}
	r.cat.setReachability(storage.ReachActive)
	if err := r.svc.Recover(r.dl()); err != nil || running() != 0 {
		t.Fatalf("recovery once back: %v, running %d", err, running())
	}
}

// A restore journal at catalog_committed whose records cannot be removed now
// stays catalog_committed, and recovery reports no error for it (R11, R12).
func TestACommittedRestoreThatCannotFinishIsNoRecoveryError(t *testing.T) {
	r := newRig(t)
	a := r.photo(r.alice, "d/a.jpg")
	r.trashAll(r.admin(), a.Asset)
	r.cat.finishRestore = errors.New("writer deadline")
	if _, err := r.svc.Restore(r.dl(), r.admin(), []id.ID{a.Asset}, ""); err != nil {
		t.Fatalf("the request succeeded: %v", err)
	}
	committed := func() int {
		return r.cat.journalsWhere(func(j trash.OperationRow) bool {
			return j.Status == trash.StatusRunning && j.Phase == trash.PhaseCatalogCommitted
		})
	}
	r.cat.setReachability(storage.ReachOffline)
	if got := r.svc.Pass(r.dl()); got.Recover != nil || committed() != 1 {
		t.Fatalf("recovery of the committed restore: %v, committed %d", got.Recover, committed())
	}
	r.cat.setReachability(storage.ReachActive)
	if got := r.svc.Pass(r.dl()); got.Recover != nil || committed() != 0 {
		t.Fatalf("recovery once back: %v, committed %d", got.Recover, committed())
	}
}

// ---- review A6: the impact's Repositories in the order of the Assets' ids ----

func TestImpactNamesTheRepositoriesInTheOrderOfTheAssetsIDs(t *testing.T) {
	r := newRig(t)
	other := id.Nth(2000)
	r.cat.repos = append(r.cat.repos, storagestore.Repo{Repository: storage.Repository{
		ID: other, Name: "Second", Path: r.fx.Dir, Reachability: storage.ReachActive, Location: id.Nth(1001),
	}})
	first, second := r.photo(r.alice, "d/a.jpg"), r.photo(r.alice, "d/b.jpg")
	if strings.Compare(first.Asset.String(), second.Asset.String()) >= 0 {
		t.Fatal("the fixture's ids are not in creation order")
	}
	r.cat.entry(first.Entry).repo = other
	got, err := r.svc.Impact(r.dl(), r.admin(), []id.ID{second.Asset, first.Asset})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Repositories) != 2 || got.Repositories[0].ID != other || got.Repositories[1].ID != r.repo {
		t.Fatalf("repositories %+v", got.Repositories)
	}
}

// ---- review A7: one acceptance is one transaction and one audit row ----

func TestAcceptingASelectionOfTwoOwnersIsOneAcceptance(t *testing.T) {
	r := newRig(t)
	a, b := r.photo(r.alice, "d/a.jpg"), r.photo(r.bob, "d/b.jpg")
	r.trashAll(r.admin(), a.Asset, b.Asset)
	r.hold(a.Entry)
	r.hold(b.Entry)
	sel, err := r.svc.Authorize(r.dl(), r.admin(), []id.ID{a.Asset, b.Asset})
	if err != nil {
		t.Fatal(err)
	}
	n, err := r.svc.AcceptRetention(r.dl(), sel, id.ID{}, owner.Everyone(), meta())
	if err != nil || n != 2 {
		t.Fatalf("accepted %d: %v", n, err)
	}
	if got := r.cat.count("trash_hold_released", ""); got != 1 {
		t.Fatalf("audit rows: %d", got)
	}
}
