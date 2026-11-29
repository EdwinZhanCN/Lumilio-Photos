package testfixture

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"server/internal/storage/access"
)

// AccessPhase0Env opts in to the repository-access Phase 0 tests. They lock
// failures repository access still has, so they fail until the phase their
// skip reason names lands, and run only when this variable is set.
const AccessPhase0Env = "LUMILIO_ACCESS_PHASE0"

// AccessPhase0 skips a repository-access Phase 0 test unless
// [AccessPhase0Env] is set. fixedBy names the phase of the plan that makes it
// pass, which removes the call.
func AccessPhase0(t testing.TB, fixedBy string) {
	t.Helper()
	if os.Getenv(AccessPhase0Env) == "" {
		t.Skipf("repository-access Phase 0: fails until %s; set %s=1 to run it", fixedBy, AccessPhase0Env)
	}
}

// MutationWait is how long a lifecycle mutation may wait for the
// Repositories it changes while a path under test is parked. A handle that
// is released before the path waits leaves nothing to wait for, so the bound
// only has to absorb scheduling.
const MutationWait = time.Second

// RequireMutationGranted runs the access half of a barrier lifecycle
// operation on the Repositories, as remove and reconnect do: it takes their
// lifecycle mutexes, enters the maintenance barrier, and waits for the
// handles already open to close. It fails the test unless all of that
// completes within [MutationWait]; the barrier then answers busy, which is
// how a lifecycle operation reports a handle held across the wait under
// test. The path is named in the failure. The barrier is left before it
// returns.
func RequireMutationGranted(t testing.TB, coordinator *access.RepositoryAccessCoordinator, path string, ids ...uuid.UUID) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), MutationWait)
	defer cancel()
	started := time.Now()
	release, err := coordinator.AcquireRepositoryLifecycleContext(ctx, ids)
	if err != nil {
		t.Errorf("%s: a lifecycle operation started while it was parked waited %s for the lifecycle mutex: %v",
			path, time.Since(started).Round(time.Millisecond), err)
		return
	}
	defer release()
	barrier := coordinator.EnterMaintenance(ids...)
	defer barrier.Leave()
	if err := barrier.DrainContext(ctx); err != nil {
		t.Errorf("%s: a maintenance barrier entered while it was parked waited %s for its open handles to close and returned busy: %v",
			path, time.Since(started).Round(time.Millisecond), err)
	}
}

// Gate parks one goroutine at a point the test chooses (a catalog write, an
// inference call, a download) until the test releases it. The first arrival
// is reported through [Gate.WaitParked]; later arrivals pass straight through
// once the gate is released. A gate releases itself when the test ends, so a
// failing test never leaves the parked goroutine behind.
type Gate struct {
	parked   chan struct{}
	released chan struct{}
	park     sync.Once
	release  sync.Once
}

// NewGate returns a closed gate owned by t.
func NewGate(t testing.TB) *Gate {
	gate := &Gate{parked: make(chan struct{}), released: make(chan struct{})}
	t.Cleanup(gate.Release)
	return gate
}

// Park reports the arrival and blocks until the gate is released or ctx ends.
func (g *Gate) Park(ctx context.Context) error {
	g.park.Do(func() { close(g.parked) })
	select {
	case <-g.released:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// WaitParked blocks until a goroutine has parked at the gate, and fails the
// test if none arrives within a generous bound.
func (g *Gate) WaitParked(t testing.TB) {
	t.Helper()
	select {
	case <-g.parked:
	case <-time.After(30 * time.Second):
		t.Fatal("the path under test never reached its gate")
	}
}

// Release opens the gate for the parked goroutine and every later arrival.
func (g *Gate) Release() {
	g.release.Do(func() { close(g.released) })
}
