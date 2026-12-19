package access

import (
	"fmt"

	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
)

// Admit counts one open handle on repo, or refuses it at once with ErrBusy: a
// barrier covers the Storage Location the row names (location-check), then
// the admit-handle cell of the Repository's gate refuses a cutover sequence
// below the one a Barrier.Commit recorded for it, and then a barrier covering
// it (INV-52). It never waits. The release it returns is idempotent. It is
// repofs.Admitter.
func (c *Coordinator) Admit(r repofs.Repo) (func(), error) {
	repo, seq := r.ID, r.Cutover.Seq()
	if err := cell.Do(c.st, func(s *state) error { return s.admitRepo(r.Location, repo, seq) }); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBusy, err)
	}
	released := cell.New(false)
	return func() {
		if cell.Do(released, func(b *bool) bool { was := *b; *b = true; return was }) {
			return
		}
		cell.Do(c.st, func(s *state) struct{} { s.releaseHandle(repo); return struct{}{} })
		c.sig.Notify()
	}, nil
}

// LocationInMaintenance reports a barrier on the Storage Location (event
// location-check): a handle whose row names it is refused, whichever
// Repository it opens.
func (c *Coordinator) LocationInMaintenance(loc id.ID) bool {
	return cell.Do(c.st, func(s *state) bool { return s.locationBarred(loc) })
}

// Barrier refuses new handles on what it covers until it is left.
type Barrier struct {
	c     *Coordinator
	repos []id.ID
	loc   id.ID
	left  *cell.Cell[bool]
}

// Enter puts the Repositories under a barrier at once; entering does not wait.
// It is entered under the lifecycle lease of everything it covers (a
// convention of the caller, DESIGN 6.6). Leave it, whatever happens.
func (c *Coordinator) Enter(repos ...id.ID) *Barrier { return c.enter(id.ID{}, repos) }

// EnterLocation puts a Storage Location and its child Repositories under one
// barrier.
func (c *Coordinator) EnterLocation(loc id.ID, children ...id.ID) *Barrier {
	return c.enter(loc, children)
}

func (c *Coordinator) enter(loc id.ID, repos []id.ID) *Barrier {
	b := &Barrier{c: c, loc: loc, left: cell.New(false)}
	seen := map[id.ID]bool{}
	for _, r := range repos {
		if !seen[r] {
			seen[r] = true
			b.repos = append(b.repos, r)
		}
	}
	cell.Do(c.st, func(s *state) struct{} { s.enterBarrier(loc, b.repos); return struct{}{} })
	return b
}

func (b *Barrier) isLeft() bool { return cell.Do(b.left, func(l *bool) bool { return *l }) }

// Drain waits until no handle is open on a covered Repository; no new one can
// open meanwhile. It waits at most BarrierDrain within dl, then answers
// ErrBusy. The barrier stays entered either way.
func (b *Barrier) Drain(dl wait.Deadline) error {
	dl = dl.Within(wait.BarrierDrain)
	w := b.c.sig.Waiter()
	for {
		if b.isLeft() {
			return ErrBarrierLeft
		}
		open := cell.Do(b.c.st, func(s *state) int { return s.openHandles(b.repos) })
		if open == 0 {
			return nil
		}
		if err := w.Wait(dl); err != nil {
			return fmt.Errorf("%w: %d repository handle(s) still open: %w", ErrBusy, open, err)
		}
	}
}

// Commit records a committed path or identity change of every covered
// Repository: it raises the Coordinator's cutover sequence by one, also when
// the barrier lists no Repository, and records the new value as the committed
// sequence of each listed one. A Repo whose Cutover was stamped before it is
// refused there from now on (INV-52; DESIGN 11, amendments 530, 532). Call it
// once the change committed in the catalog.
func (b *Barrier) Commit() error {
	if b.isLeft() {
		return ErrBarrierLeft
	}
	cell.Do(b.c.st, func(s *state) struct{} { s.commitBarrier(b.repos); return struct{}{} })
	return nil
}

// Leave lifts the barrier. It is idempotent.
func (b *Barrier) Leave() {
	if b == nil {
		return
	}
	if cell.Do(b.left, func(l *bool) bool { was := *l; *l = true; return was }) {
		return
	}
	cell.Do(b.c.st, func(s *state) struct{} { s.leaveBarrier(b.loc, b.repos); return struct{}{} })
	b.c.sig.Notify()
}

// Lifecycle binds the generation's LifecycleFS to this barrier: its calls skip
// admission and count no handle, and work only on a Repository the barrier
// listed and has drained, while the barrier is entered. An unlisted or
// not-yet-drained Repository is ErrBusy; after Leave, ErrBarrierLeft.
func (b *Barrier) Lifecycle(l repofs.LifecycleFS) repofs.LifecycleFS {
	return repofs.UnderBarrier(l, barrierToken{b})
}

type barrierToken struct{ b *Barrier }

func (t barrierToken) Owns(repo id.ID) error {
	b := t.b
	if b.isLeft() {
		return ErrBarrierLeft
	}
	listed := false
	for _, r := range b.repos {
		if r == repo {
			listed = true
		}
	}
	if !listed {
		return fmt.Errorf("%w: the barrier does not cover this repository", ErrBusy)
	}
	if !cell.Do(b.c.st, func(s *state) bool { return s.drainedUnder(repo) }) {
		return fmt.Errorf("%w: the repository is not drained", ErrBusy)
	}
	return nil
}
