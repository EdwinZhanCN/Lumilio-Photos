package ops_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/compose"
	"lumilio.dev/server/internal/storage/ops"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// A change the Desktop has not seen is answered at once, and the list it reads
// next holds it.
func TestAwaitChangeAnswersWhatTheDesktopHasNotSeen(t *testing.T) {
	w := newWorld(t)
	h, _ := w.hosts(true)
	first, err := h.AwaitChange(w.dl(), 0)
	if err != nil || first == 0 {
		t.Fatalf("the first read: %d, %v", first, err)
	}
	a, err := h.Create(w.dl(), hostCreate("t-1", storage.HostActionAuthorizeStorageLocation))
	if err != nil {
		t.Fatal(err)
	}
	second, err := h.AwaitChange(w.dl(), first)
	if err != nil || second == first {
		t.Fatalf("after a create: %d, %v", second, err)
	}
	if list, err := h.Waiting(w.dl()); err != nil || len(list) != 1 || list[0].Action.ActionID != a.Action.ActionID {
		t.Fatalf("waiting: %+v %v", list, err)
	}
	if _, err := h.Cancel(w.dl(), a.Action.ActionID, admin1); err != nil {
		t.Fatal(err)
	}
	third, err := h.AwaitChange(w.dl(), second)
	if err != nil || third == second {
		t.Fatalf("after a cancel: %d, %v", third, err)
	}
	if list, err := h.Waiting(w.dl()); err != nil || len(list) != 0 {
		t.Fatalf("waiting after the cancel: %+v %v", list, err)
	}
	// Nothing new: the same version when the wait runs out, an error only when
	// it is cancelled.
	if same, err := h.AwaitChange(wait.TryOnly.Start(w.clk), third); err != nil || same != third {
		t.Fatalf("nothing new: %d, %v", same, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := h.AwaitChange(wait.FromRequest(ctx, wait.HostPoll, w.clk), third); !errors.Is(err, wait.ErrCancelled) {
		t.Fatalf("cancelled: %v", err)
	}
}

// A waiting Desktop is woken by the create.
func TestAwaitChangeIsWoken(t *testing.T) {
	w := newWorld(t)
	h, _ := w.hosts(true)
	seen, err := h.AwaitChange(w.dl(), 0)
	if err != nil {
		t.Fatal(err)
	}
	g := run.NewGroup(w.clk)
	var woken uint64
	var werr error
	done := wait.NewGate()
	g.Go("await", func(wait.Deadline) {
		defer done.Open()
		woken, werr = h.AwaitChange(w.dl(), seen)
	})
	w.clk.BlockUntil(1) // the wait has begun
	if _, err := h.Create(w.dl(), hostCreate("t-1", storage.HostActionOpenRepository)); err != nil {
		t.Fatal(err)
	}
	if err := done.Wait(wait.Cleanup.Start(clock.System())); err != nil || werr != nil || woken == seen {
		t.Fatalf("woken at %d: %v %v", woken, werr, err)
	}
}

// No generation answers a version of an earlier one, or the Desktop would take
// its list for the one it has.
func TestAGenerationRepeatsNoVersion(t *testing.T) {
	w := newWorld(t)
	first, _ := w.hosts(true)
	if _, err := first.Create(w.dl(), hostCreate("t-1", storage.HostActionOpenRepository)); err != nil {
		t.Fatal(err)
	}
	seen, err := first.AwaitChange(w.dl(), 0)
	if err != nil {
		t.Fatal(err)
	}
	w.advance(time.Second)
	next, _ := w.hosts(true)
	if v, err := next.AwaitChange(wait.TryOnly.Start(w.clk), seen); err != nil || v <= seen {
		t.Errorf("the next generation answers %d after %d: %v", v, seen, err)
	}
}

// A run whose caller left still settles its task: one nobody settles stays
// running until the next start, and cannot be cancelled.
func TestARunOutlivesItsCaller(t *testing.T) {
	w := newWorld(t)
	h, cat := w.hosts(true)
	a, err := h.Create(w.dl(), hostCreate("t-1", storage.HostActionAuthorizeStorageLocation))
	if err != nil {
		t.Fatal(err)
	}
	dir := tempDir(t)
	if err := os.WriteFile(filepath.Join(dir, "keep.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cat.onAdmit = func(storagestore.NewLocation) { cancel() }
	cat.failAdd = wait.ErrCancelled
	got, err := h.Execute(wait.FromRequest(ctx, wait.Lease, w.clk), ops.ExecuteInput{ActionID: a.Action.ActionID, Nonce: a.Action.Nonce, SelectedPath: dir})
	if ctx.Err() == nil || err == nil || got.State != storage.HostActionFailed {
		t.Fatalf("the run ended as %q: %v", got.State, err)
	}
}

// The folder is the one that was picked, to the last space of its name; on
// Windows, where no name ends in one, to the first.
func TestAPickedNameKeepsItsSpaces(t *testing.T) {
	w := newWorld(t)
	h, _ := w.hosts(true)
	around := tempDir(t)
	spaced := " Photos "
	if runtime.GOOS == "windows" {
		spaced = " Photos"
	}
	for _, name := range []string{"Photos", spaced} {
		if err := os.MkdirAll(filepath.Join(around, name, "kept"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	a, err := h.Create(w.dl(), hostCreate("t-1", storage.HostActionAuthorizeStorageLocation))
	if err != nil {
		t.Fatal(err)
	}
	picked := filepath.Join(around, spaced)
	got, err := h.Execute(w.dl(), ops.ExecuteInput{ActionID: a.Action.ActionID, Nonce: a.Action.Nonce, SelectedPath: picked})
	if err != nil {
		t.Fatal(err)
	}
	if l := w.location(mustID(t, got.Result.StorageLocationID)); l.Path != picked {
		t.Errorf("registered %q", l.Path)
	}
}

// The names are the catalog's, not what the requester typed.
func TestWaitingNamesWhoAsksAndWhatIsLocated(t *testing.T) {
	w := newWorld(t)
	h, _ := w.hosts(true)
	w.externalWithChild(extLoc, extKid, "Archive")
	location := hostCreate("t-1", storage.HostActionLocateStorageLocation)
	location.Summary = storage.HostActionSummary{Name: "typed", StorageLocationID: extLoc.String()}
	repository := hostCreate("t-2", storage.HostActionLocateRepository)
	repository.Summary = storage.HostActionSummary{RepositoryID: extKid.String()}
	gone := hostCreate("t-3", storage.HostActionLocateRepository)
	gone.Summary = storage.HostActionSummary{RepositoryID: extLoc.String()}
	gone.ActorUserID = nil
	for _, in := range []storage.HostActionCreate{location, repository, gone, hostCreate("t-4", storage.HostActionAuthorizeStorageLocation)} {
		if _, err := h.Create(w.dl(), in); err != nil {
			t.Fatal(err)
		}
		w.advance(1)
	}
	list, err := h.Waiting(w.dl())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]compose.HostActionNames{}
	for _, item := range list {
		got[item.Action.RequestID] = item.Names
	}
	want := map[string]compose.HostActionNames{"t-1": {Actor: "root", Target: "Archive"}, "t-2": {Actor: "root", Target: "Kid"}, "t-3": {}, "t-4": {Actor: "root"}}
	for key, names := range want {
		if got[key] != names {
			t.Errorf("%s: %+v, want %+v", key, got[key], names)
		}
	}
}

// A task stopped at a review waits for the administrator, not for a folder.
func TestATaskAtAReviewIsNotWaitingForAFolder(t *testing.T) {
	w := newWorld(t)
	h, _ := w.hosts(true)
	a, err := h.Create(w.dl(), hostCreate("t-1", storage.HostActionAuthorizeStorageLocation))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := h.Execute(w.dl(), ops.ExecuteInput{ActionID: a.Action.ActionID, Nonce: a.Action.Nonce, SelectedPath: w.folder("ext")})
	if got.State != storage.HostActionNeedsDecisionRisk {
		t.Fatalf("executed: %+v", got)
	}
	if got.HostInstanceID == "" {
		t.Error("the run names no host")
	}
	if list, err := h.Waiting(w.dl()); err != nil || len(list) != 0 {
		t.Errorf("waiting: %+v %v", list, err)
	}
}
