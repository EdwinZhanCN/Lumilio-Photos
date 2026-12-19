package ops_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/scan"
	"lumilio.dev/server/internal/scan/ops"
)

// key is the catalog key of a directory path.
func (r *rig) key(rel string) string {
	r.t.Helper()
	k, err := r.fx.Repo.Rules.PathKey(rel)
	if err != nil {
		r.t.Fatal(err)
	}
	return k
}

// once runs f the first time a directory is read from the catalog, after the
// walk listed it: the race a real tree has between the two.
func (r *rig) once(dir string, f func()) {
	r.t.Helper()
	key, done := r.key(dir), false
	r.cat.afterListed = func(k string) {
		if k == key && !done {
			done = true
			f()
		}
	}
}

func (r *rig) mkdir(rel string) {
	r.t.Helper()
	if err := os.MkdirAll(filepath.Join(r.fx.Dir, filepath.FromSlash(rel)), 0o755); err != nil {
		r.t.Fatal(err)
	}
}

// A row whose path became another kind is proven gone before it is replaced
// (DESIGN 11, ProveAbsent). When the proof fails because the file is back, the
// row stays, the write at its key is dropped and the failure is counted.
func TestKindChangedRowStaysWhenTheFileIsBackAtTheProof(t *testing.T) {
	r := newRig(t)
	r.put(one, "bytes of one")
	r.run(r.request(""))
	r.remove(one)
	r.put(one+"/inner.jpg", "bytes inside a directory")
	r.once("inbox", func() {
		r.remove(one)
		r.put(one, "bytes of one")
	})
	got := r.run(r.request(""))
	if got.State != scan.ScanCompleted || got.Counters.Errors != 1 || got.Counters.Missing != 0 {
		t.Fatalf("scan = %+v", got)
	}
	if e, ok := r.live(one); !ok || e.State != asset.EntryPresent || e.Kind != asset.File {
		t.Fatalf("the row at the path = %+v, %v", e, ok)
	}
}

// An Absent row whose file is back at the proof is not an error: the bare
// ErrNotAbsent is the old probe's false, and the row stays.
func TestAbsentRowStaysWhenTheFileIsBackAtTheProof(t *testing.T) {
	r := newRig(t)
	r.put(one, "bytes of one")
	r.run(r.request(""))
	r.remove(one)
	r.once("inbox", func() { r.put(one, "bytes of one") })
	got := r.run(r.request(""))
	if got.State != scan.ScanCompleted || got.Counters.Errors != 0 || got.Counters.Missing != 0 {
		t.Fatalf("scan = %+v", got)
	}
	if e, ok := r.live(one); !ok || e.State != asset.EntryPresent {
		t.Fatalf("the row at the path = %+v, %v", e, ok)
	}
}

// A sweep of a vanished directory proves the directory gone again before every
// page after the first; when it is back, the sweep stops and the rest stays live,
// the directory row with it, for the next walk (DESIGN 11).
func TestSweepStopsPartWayWhenTheDirectoryIsBack(t *testing.T) {
	r := newRig(t)
	const n = 150
	for i := range n {
		r.put(fmt.Sprintf("bulk/f%03d.jpg", i), fmt.Sprintf("bytes %d", i))
	}
	r.run(r.request(""))
	r.remove("bulk")
	pages := 0
	r.cat.beforePage = func() {
		if pages++; pages == 2 {
			r.mkdir("bulk")
		}
	}
	got := r.run(r.request(""))
	if got.State != scan.ScanCompleted || got.Counters.Missing == 0 || got.Counters.Missing >= n {
		t.Fatalf("a part-way sweep marks some of the rows: %+v", got.Counters)
	}
	if e, ok := r.live("bulk"); !ok || e.Kind != asset.Directory {
		t.Fatalf("the directory row = %+v, %v", e, ok)
	}
	live := 0
	for _, c := range r.children("bulk") {
		if c.State != asset.EntryMissing {
			live++
		}
	}
	if live == 0 || live+int(got.Counters.Missing) != n {
		t.Fatalf("live %d + missing %d != %d", live, got.Counters.Missing, n)
	}
	// The next walk, with the directory really gone, finishes the sweep.
	r.cat.beforePage = nil
	r.remove("bulk")
	r.run(r.request(""))
	if _, ok := r.live("bulk"); ok {
		t.Fatal("the next walk left the directory live")
	}
	for _, c := range r.children("bulk") {
		if c.State != asset.EntryMissing {
			t.Fatalf("%s is still live", c.Path)
		}
	}
}

// A batch the plan could not have made fails every time: the scan ends failed
// (E223), and no retry error is returned.
func TestInvalidBatchEndsTheScanFailed(t *testing.T) {
	r := newRig(t)
	r.put(one, "bytes of one")
	sid := r.request("")
	r.cat.applyErr = fmt.Errorf("%w: a batch with no key", scan.ErrInvalid)
	turn, err := r.svc.RunTurn(r.dl(), r.repo)
	if err != nil || turn.More || turn.State != scan.ScanFailed {
		t.Fatalf("turn = %+v, %v", turn, err)
	}
	got, err := r.cat.Get(nil, r.dl(), r.repo, sid)
	if err != nil || got.State != scan.ScanFailed || got.FinishedAt == nil {
		t.Fatalf("scan = %+v, %v", got, err)
	}
}

// walkOnly turns the walk until it ends, leaving every new file pending.
func (r *rig) walkOnly() {
	r.t.Helper()
	for i := 0; i < 100; i++ {
		turn, err := r.svc.RunTurn(r.dl(), r.repo)
		if err != nil {
			r.t.Fatal(err)
		}
		if !turn.More {
			return
		}
	}
	r.t.Fatal("the walk does not end")
}

// A file replaced by a symlink after the walk changed while it was hashed: the
// row stays pending, the pass defers it and binds the others (legacy:
// ErrRepositoryFileUnstable).
func TestHashDefersAFileThatChangedAfterTheWalk(t *testing.T) {
	r := newRig(t)
	r.put(one, "bytes of one")
	r.put(two, "bytes of two")
	r.request("")
	r.walkOnly()
	r.remove(one)
	if err := os.Symlink("two.jpg", filepath.Join(r.fx.Dir, filepath.FromSlash(one))); err != nil {
		t.Fatal(err)
	}
	h, err := r.svc.HashPending(r.dl(), r.repo, 32)
	if err != nil {
		t.Fatal(err)
	}
	if h.Bound != 1 || h.Deferred != 1 || h.Errors != 0 || h.More {
		t.Fatalf("hash = %+v", h)
	}
	if e, ok := r.row(one); !ok || e.State != asset.EntryPendingHash {
		t.Fatalf("the unstable row = %+v, %v", e, ok)
	}
}

// A file gone before it was hashed is deferred too: the next walk proves the
// absence.
func TestHashDefersAFileGoneBeforeItWasHashed(t *testing.T) {
	r := newRig(t)
	r.put(one, "bytes of one")
	r.request("")
	r.walkOnly()
	r.remove(one)
	h, err := r.svc.HashPending(r.dl(), r.repo, 32)
	if err != nil || h.Deferred != 1 || h.Bound != 0 || h.Errors != 0 {
		t.Fatalf("hash = %+v, %v", h, err)
	}
	if e, ok := r.row(one); !ok || e.State != asset.EntryPendingHash {
		t.Fatalf("the row = %+v, %v", e, ok)
	}
}

// A path that is no regular file any more is marked unsupported under the tuple
// it was read under, not counted as an error.
func TestHashMarksAnEntryThatIsNoFileUnsupported(t *testing.T) {
	r := newRig(t)
	r.put(one, "bytes of one")
	r.request("")
	r.walkOnly()
	r.remove(one)
	r.mkdir(one)
	h, err := r.svc.HashPending(r.dl(), r.repo, 32)
	if err != nil || h.Bound != 0 || h.Errors != 0 || h.Deferred != 0 {
		t.Fatalf("hash = %+v, %v", h, err)
	}
	if e, ok := r.row(one); !ok || e.State != asset.EntryUnsupported {
		t.Fatalf("the row = %+v, %v", e, ok)
	}
}

// A Repository that went offline leaves its pending rows as they are, and a
// full page still says there is more (legacy: hash.go:71-73).
func TestHashOfAnOfflineRepositoryKeepsItsPendingRowsAndMore(t *testing.T) {
	r := newRig(t)
	r.put(one, "bytes of one")
	r.put(two, "bytes of two")
	r.request("")
	r.walkOnly()
	r.remove(".lumiliorepo")
	h, err := r.svc.HashPending(r.dl(), r.repo, 1)
	if err != nil || h.Bound != 0 || h.Errors != 0 || h.Deferred != 0 || !h.More {
		t.Fatalf("hash = %+v, %v", h, err)
	}
	for _, rel := range []string{one, two} {
		if e, ok := r.row(rel); !ok || e.State != asset.EntryPendingHash {
			t.Fatalf("%s = %+v, %v", rel, e, ok)
		}
	}
}

// A scan relocated between a turn's read and its directory commit (a Repository
// reconnect, amendment 477) is ended by the cutover: the commit's write is
// refused by the cell `cancelled` x `progress`, and the turn answers More with no
// error and no Finish, so the next turn starts the scan the cutover queued.
func TestTurnWhoseScanWasRelocatedAnswersMoreAndTheNextTurnStartsTheQueuedScan(t *testing.T) {
	r := newRig(t)
	r.put(one, "bytes of one")
	old := r.request("")
	var queued scan.Scan
	relocated := false
	r.cat.beforeApply = func() {
		if relocated {
			return
		}
		relocated = true
		if _, err := wr(r.cat, scans.Relocate(r.repo)); err != nil {
			t.Fatal(err)
		}
		got, err := r.cat.Request(ops.Background, r.dl(), r.repo, scan.Request{Trigger: scan.TriggerManual, RequestedBy: ops.InitialScanBy})
		if err != nil {
			t.Fatal(err)
		}
		queued = got.Scan
	}
	turn, err := r.svc.RunTurn(r.dl(), r.repo)
	if err != nil || !turn.More || turn.NotBefore != (time.Time{}) {
		t.Fatalf("turn = %+v, %v", turn, err)
	}
	if r.cat.finishes != 0 {
		t.Fatalf("the refused turn finished its scan %d times", r.cat.finishes)
	}
	ended, err := r.cat.Get(nil, r.dl(), r.repo, old)
	if err != nil || ended.State != scan.ScanCancelled || !ended.CancelRequested || ended.FinishedAt == nil {
		t.Fatalf("the relocated scan = %+v, %v", ended, err)
	}
	// The rows of the directory the refused commit would have written are not
	// there: it was refused whole.
	if _, ok := r.row(one); ok {
		t.Fatal("a refused turn wrote an entry")
	}
	got := r.run(queued.ID)
	if got.State != scan.ScanCompleted || got.Counters.NewEntries == 0 {
		t.Fatalf("the queued scan = %+v", got)
	}
	if _, ok := r.live(one); !ok {
		t.Fatal("the queued scan did not index the file")
	}
}
