// Package ops is the operations of the Repository trash: the Delete and the
// Restore of a selection of Assets as journaled step lists (DESIGN 6.8), the
// recovery of the journals a crash left, the purges (delete permanently, empty
// trash, remove missing, expiry), the rebuild of the Trash from the info
// records on disk, the acceptance of the retention of an inherited Trash and
// the hourly maintenance pass (legacy: server/internal/storage/trash,
// server/internal/lifecycle, server/app/trash_maintenance.go). Every
// transaction body is a function of trash/store; every decision is
// internal/trash's. This package decides on which lane a transaction runs,
// what is claimed, in which order the files and the catalog change, and which
// refusal each failure is.
package ops

import (
	"fmt"
	"slices"

	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/trash"
)

// ErrStopped is a trash action begun after Quiesce: the generation is ending
// and no further action may start (DESIGN 8.3). It is a busy Repository, which
// the edge answers repository/busy.
var ErrStopped = fmt.Errorf("%w: the trash is stopping", storage.ErrRepositoryBusy)

// errClaimed is a claim some other action holds: the whole claim set is not
// taken (trash-claim K1 in state held). It wraps ErrRepositoryBusy so the
// request answers busy and retries.
func errClaimed(key string) error {
	return fmt.Errorf("%w: another Trash action holds %s", storage.ErrRepositoryBusy, key)
}

// claimState is the memory of trash-claim: the keys held and how many trash
// actions of the generation run (Delete, Restore, purges, recovery, rebuild,
// expiry and the maintenance pass). stopped is Quiesce's.
type claimState struct {
	held    map[string]struct{}
	running int
	stopped bool
	// broken is a release the table refused (K2); see Claim.
	broken error
}

// Claims is the memory machine `trash-claim` (DESIGN 6.6 row 4): a set of keys
// each held by one action until its release closure runs. A claim takes every
// key or none at once and never waits, so an action may hold its keys while it
// waits for the writer without making any other action wait behind it
// (INV-32). It also counts the running actions, which Quiesce waits for.
type Claims struct {
	c    *cell.Cell[claimState]
	idle wait.Signal
}

// NewClaims returns an empty claim set.
func NewClaims() *Claims {
	return &Claims{c: cell.New(claimState{held: map[string]struct{}{}})}
}

// Enter registers one trash action of the generation: the returned function,
// idempotent, says it has returned. After Quiesce it is ErrStopped and no
// action runs.
func (c *Claims) Enter() (func(), error) {
	if !cell.Do(c.c, func(s *claimState) bool {
		if s.stopped {
			return false
		}
		s.running++
		return true
	}) {
		return func() {}, ErrStopped
	}
	return once(func() {
		cell.Do(c.c, func(s *claimState) struct{} { s.running--; return struct{}{} })
		c.idle.Notify()
	}), nil
}

// Claim is K1: it takes every key or none, keys repeated inside the call once.
// A key some action holds is `held x K1`, errClaimed naming it with the
// table's refusal, and nothing is taken (`free x K1` refused for the call's
// other keys). The release is K2 (`held -> free`) and is idempotent: it frees
// only what this call took. Each change of a key is a step of
// trash.ClaimTable. The stop of Quiesce is no outcome of K1 (amendment 536):
// Claim does not read it; Enter refuses an action before its first claim.
func (c *Claims) Claim(keys ...string) (func(), error) {
	// The steps of the table are decided before the cell, whose body is a
	// leaf: a key's change is fixed by its state alone (`held x K1` is a
	// refusal, `free x K1 -> held`), so the body applies these answers.
	heldRefusal := trash.Take(trash.ClaimTable, trash.ClaimHeld, trash.ClaimOnK1Claim, trash.ClaimHeld)
	freeRefusal := trash.Take(trash.ClaimTable, trash.ClaimFree, trash.ClaimOnK1Claim, trash.ClaimHeld)
	type taken struct {
		keys   []string
		busy   string
		broken error
	}
	got := cell.Do(c.c, func(s *claimState) taken {
		if s.broken != nil {
			return taken{broken: s.broken}
		}
		for _, k := range keys {
			if _, held := s.held[k]; held {
				return taken{busy: k}
			}
		}
		if freeRefusal != nil {
			return taken{}
		}
		var out []string
		for _, k := range keys {
			if _, dup := s.held[k]; dup {
				continue
			}
			s.held[k] = struct{}{}
			out = append(out, k)
		}
		return taken{keys: out}
	})
	switch {
	case got.broken != nil:
		return func() {}, got.broken
	case got.busy != "" && heldRefusal == nil:
		return func() {}, fmt.Errorf("%w: held x K1 is not a refusal", trash.ErrTarget)
	case got.busy != "":
		return func() {}, fmt.Errorf("%w: %w", errClaimed(got.busy), heldRefusal)
	case freeRefusal != nil:
		return func() {}, freeRefusal
	}
	return once(func() {
		// K2 of a key this call took: `held -> free`. A refusal would be a
		// table that no longer matches the machine: the keys are freed so no
		// action is blocked for good, and every later Claim answers the
		// refusal.
		releaseRefusal := trash.Take(trash.ClaimTable, trash.ClaimHeld, trash.ClaimOnK2Release, trash.ClaimFree)
		cell.Do(c.c, func(s *claimState) struct{} {
			if releaseRefusal != nil && s.broken == nil {
				s.broken = releaseRefusal
			}
			for _, k := range got.keys {
				delete(s.held, k)
			}
			return struct{}{}
		})
	}), nil
}

// Holds is K3: whether a key is claimed now.
func (c *Claims) Holds(key string) bool {
	return cell.Do(c.c, func(s *claimState) bool { _, ok := s.held[key]; return ok })
}

// Running is how many trash actions of the generation run.
func (c *Claims) Running() int { return cell.Do(c.c, func(s *claimState) int { return s.running }) }

// Quiesce refuses every later action (Enter answers ErrStopped) and waits,
// within dl, until none runs (DESIGN 8.3: INV-32 and the join of the
// maintenance loop). It may be called again until it returns nil.
func (c *Claims) Quiesce(dl wait.Deadline) error {
	w := c.idle.Waiter()
	cell.Do(c.c, func(s *claimState) struct{} { s.stopped = true; return struct{}{} })
	for c.Running() > 0 {
		if err := w.Wait(dl); err != nil {
			return fmt.Errorf("trash actions still running (%d): %w", c.Running(), err)
		}
	}
	return nil
}

// Stopped reports that Quiesce was called: an action in its file steps checks
// it between two moves (amendments 065, 070).
func (c *Claims) Stopped() bool { return cell.Do(c.c, func(s *claimState) bool { return s.stopped }) }

// releases collects the releases of claims taken one at a time.
type releases []func()

func (r releases) release() {
	for _, f := range slices.Backward(r) {
		f()
	}
}

// once makes f run at most once, however often the closure is called.
func once(f func()) func() {
	done := cell.New(false)
	return func() {
		if cell.Do(done, func(d *bool) bool {
			was := *d
			*d = true
			return !was
		}) {
			f()
		}
	}
}
