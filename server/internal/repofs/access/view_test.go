package access

import (
	"errors"
	"io"
	"testing"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/repofstest"
	"lumilio.dev/server/internal/repofs/states"
)

// reader is a real catalog's Reader, with no schema: View needs a snapshot,
// not a table.
func reader(t *testing.T) (*catalog.Reader, *clock.Fake) {
	t.Helper()
	return catalogtest.Open(t).Reader(), clock.NewFake(epoch)
}

var one = catalogtest.Probe(func() {})

// stamp is the Cutover of one View, as a caller's adapter reads it.
func stamp(t *testing.T, st Stamper, rd *catalog.Reader, clk clock.Clock) repofs.Cutover {
	t.Helper()
	got, err := View(st, rd, wait.ReadSnapshot.Start(clk), one)
	if err != nil {
		t.Fatalf("view: %v", err)
	}
	if got.Value != 1 {
		t.Fatalf("view read %d", got.Value)
	}
	return got.Cutover
}

func stampedRow(r id.ID, c repofs.Cutover) repofs.Repo {
	return repofs.Repo{ID: r, Location: homeLocation, Cutover: c}
}

func gateOf(co *Coordinator, r id.ID) (states.Gate, bool) {
	return cell.Do(co.st, func(s *state) gateRead { return s.readGate(r) }).get()
}

// Test reads of the state, run inside the cell.
func (s *state) readGate(r id.ID) gateRead { g, ok := s.gates[r]; return gateRead{g, ok} }
func (s *state) gateCount() int            { return len(s.gates) }
func (s *state) leaseCount() int           { return len(s.leases) }

type gateRead struct {
	g  *states.Gate
	ok bool
}

func (g gateRead) get() (states.Gate, bool) {
	if !g.ok {
		return states.Gate{}, false
	}
	return *g.g, true
}

func admits(t *testing.T, co *Coordinator, r repofs.Repo) {
	t.Helper()
	rel, err := co.Admit(r)
	if err != nil {
		t.Fatalf("admit %v (sequence %d): %v", r.ID, r.Cutover.Seq(), err)
	}
	rel()
}

// The sequence, as amendment 530 lists it: a Cutover stamped before a Commit
// is refused on a listed Repository with the gate unchanged, admitted on an
// unlisted one; one stamped after it is admitted.
func TestStampedBeforeACommitIsRefusedOnlyWhereItCommitted(t *testing.T) {
	co, _ := fixture()
	rd, clk := reader(t)
	r := ids(2)
	before := stamp(t, co.Stamper(), rd, clk)
	if before.Seq() != 0 {
		t.Fatalf("a new Coordinator's sequence is %d", before.Seq())
	}
	b := co.Enter(r[0])
	if err := b.Commit(); err != nil {
		t.Fatal(err)
	}
	b.Leave()
	g, _ := gateOf(co, r[0])
	_, err := co.Admit(stampedRow(r[0], before))
	if !errors.Is(err, ErrBusy) || !errors.Is(err, states.ErrBusy) {
		t.Fatalf("stamped before the commit, on the committed Repository: %v", err)
	}
	if after, _ := gateOf(co, r[0]); after != g {
		t.Fatalf("a refusal changed the gate: %+v, then %+v", g, after)
	}
	admits(t, co, stampedRow(r[1], before))
	after := stamp(t, co.Stamper(), rd, clk)
	if after.Seq() != 1 {
		t.Fatalf("one commit raised the sequence to %d", after.Seq())
	}
	admits(t, co, stampedRow(r[0], after))
}

// The zero Cutover is admitted until the first commit on its Repository; a
// commit on another Repository does not refuse it.
func TestZeroCutoverIsAdmittedUntilItsRepositoryCommits(t *testing.T) {
	co, _ := fixture()
	r := ids(2)
	admits(t, co, stampedRow(r[0], repofs.Cutover{}))
	other := co.Enter(r[1])
	if err := other.Commit(); err != nil {
		t.Fatal(err)
	}
	other.Leave()
	admits(t, co, stampedRow(r[0], repofs.Cutover{}))
	own := co.Enter(r[0])
	if err := own.Commit(); err != nil {
		t.Fatal(err)
	}
	own.Leave()
	if _, err := co.Admit(stampedRow(r[0], repofs.Cutover{})); !errors.Is(err, ErrBusy) {
		t.Fatalf("the zero Cutover after its Repository's commit: %v", err)
	}
}

// A Commit of a Location barrier with no child raises the sequence and
// records nothing: no gate is made or changed.
func TestLocationCommitWithNoChildRaisesTheSequenceOnly(t *testing.T) {
	co, _ := fixture()
	rd, clk := reader(t)
	b := co.EnterLocation(id.Nth(70))
	if err := b.Commit(); err != nil {
		t.Fatal(err)
	}
	b.Leave()
	if n := cell.Do(co.st, func(s *state) int { return s.gateCount() }); n != 0 {
		t.Fatalf("a commit with no Repository made %d gates", n)
	}
	if got := stamp(t, co.Stamper(), rd, clk); got.Seq() != 1 {
		t.Fatalf("sequence after the commit: %d", got.Seq())
	}
	admits(t, co, stampedRow(ids(1)[0], repofs.Cutover{}))
}

// View reads the sequence before read runs: a read that commits a barrier gets
// its own Stamped refused on the committed Repository.
func TestViewReadsTheSequenceBeforeTheSnapshot(t *testing.T) {
	co, _ := fixture()
	rd, clk := reader(t)
	r := ids(1)[0]
	var commitErr error
	got, err := View(co.Stamper(), rd, wait.ReadSnapshot.Start(clk), catalogtest.Probe(func() {
		b := co.Enter(r)
		defer b.Leave()
		commitErr = b.Commit()
	}))
	if err != nil || commitErr != nil {
		t.Fatal(err, commitErr)
	}
	if got.Cutover.Seq() != 0 {
		t.Fatalf("View stamped %d, the sequence after its read", got.Cutover.Seq())
	}
	if _, err := co.Admit(stampedRow(r, got.Cutover)); !errors.Is(err, ErrBusy) {
		t.Fatalf("a Stamped whose read committed: %v", err)
	}
}

// View's error answer is the zero Stamped and the error as catalog.View gave
// it (a nil reader is catalog.ErrStopped), though the sequence is not zero.
func TestViewErrorIsTheZeroStamped(t *testing.T) {
	co, clk := fixture()
	b := co.EnterLocation(id.Nth(71))
	if err := b.Commit(); err != nil {
		t.Fatal(err)
	}
	b.Leave()
	got, err := View(co.Stamper(), nil, wait.ReadSnapshot.Start(clk), one)
	if !errors.Is(err, catalog.ErrStopped) {
		t.Fatalf("error: %v", err)
	}
	if got != (Stamped[int]{}) {
		t.Fatalf("error answer %+v, want the zero Stamped", got)
	}
}

// The zero Stamper reads the zero Cutover.
func TestZeroStamperStampsZero(t *testing.T) {
	co, _ := fixture()
	rd, clk := reader(t)
	b := co.EnterLocation(id.Nth(72))
	if err := b.Commit(); err != nil {
		t.Fatal(err)
	}
	b.Leave()
	if got := stamp(t, Stamper{}, rd, clk); got.Seq() != 0 {
		t.Fatalf("zero Stamper: %d", got.Seq())
	}
	if got := stamp(t, co.Stamper(), rd, clk); got.Seq() != 1 {
		t.Fatalf("the Coordinator's Stamper: %d", got.Seq())
	}
}

// A gate a detach committed stays, with its committed sequence (E197: gates
// are never pruned), so a Repo stamped before the detach stays refused.
func TestCommittedGateIsNeverPruned(t *testing.T) {
	co, _ := fixture()
	rd, clk := reader(t)
	r := ids(2)
	before := stamp(t, co.Stamper(), rd, clk)
	detach := co.Enter(r[0])
	if err := detach.Drain(wait.TryOnly.Start(clk)); err != nil {
		t.Fatal(err)
	}
	if err := detach.Commit(); err != nil {
		t.Fatal(err)
	}
	detach.Leave()
	later := co.Enter(r[1])
	if err := later.Commit(); err != nil {
		t.Fatal(err)
	}
	later.Leave()
	g, ok := gateOf(co, r[0])
	if !ok || g.Committed != 1 || g.State() != states.BarrierOpenIdle {
		t.Fatalf("the detached Repository's gate: %+v (kept %v)", g, ok)
	}
	if _, err := co.Admit(stampedRow(r[0], before)); !errors.Is(err, ErrBusy) {
		t.Fatalf("a Repo stamped before the detach: %v", err)
	}
}

// drainingAdmitter is the real Coordinator's admission with a barrier entered
// on the Repository just after the first handle is counted, and its drain
// started: the literal that holds the handle can call nothing that waits
// (rule no-wait-holding-handle), so the barrier enters here, while the handle
// is held and before its first Stream. The test reads the release count
// inside the second Stream to see that the handle is still held there.
type drainingAdmitter struct {
	co      *Coordinator
	c       *clock.Fake
	g       *run.Group
	out     *wait.Queue[error]
	b       *Barrier
	admits  int
	release int
}

func (a *drainingAdmitter) Admit(r repofs.Repo) (func(), error) {
	rel, err := a.co.Admit(r)
	if err != nil {
		return nil, err
	}
	a.admits++
	if a.b != nil {
		return rel, nil
	}
	a.b = a.co.Enter(r.ID)
	a.g.Go("drain", func(wait.Deadline) { a.out.TryPut(a.b.Drain(wait.Shutdown.Start(a.c))) })
	a.c.BlockUntil(1)
	return func() {
		a.release++
		rel()
	}, nil
}

// The real drain across the Streams of one Handle (amendment 528; repofs
// review note A3): a barrier entered while the handle is held refuses neither
// open, its drain waits until the WithHandle returns, and a new handle is
// refused until it is left.
func TestDrainWaitsForAHandleAcrossItsStreams(t *testing.T) {
	f := repofstest.New(t, "", "")
	f.Write(t, "inbox/a.jpg", "original", 0o600)
	f.Write(t, ".lumilio/cache/artifacts/web.jpg", "derivative", 0o600)
	co, c := fixture()
	a := &drainingAdmitter{co: co, c: c, g: run.NewGroup(c), out: wait.NewQueue[error](1)}
	reads := repofs.NewReads(repofs.Env{Admit: a})
	orig, err := repofs.ParseMedia("inbox/a.jpg")
	if err != nil {
		t.Fatal(err)
	}
	web, err := repofs.ParsePrivate(".lumilio/cache/artifacts/web.jpg")
	if err != nil {
		t.Fatal(err)
	}
	var first, second string
	var heldDuringSecond bool
	err = reads.WithHandle(f.Repo, func(h repofs.Handle) error {
		if err := h.Stream(orig, func(r io.ReadSeeker, _, _ int64) error {
			bs, err := io.ReadAll(r)
			first = string(bs)
			return err
		}); err != nil {
			return err
		}
		return h.Stream(web, func(r io.ReadSeeker, _, _ int64) error {
			heldDuringSecond = a.release == 0
			bs, err := io.ReadAll(r)
			second = string(bs)
			return err
		})
	})
	if err != nil {
		t.Fatalf("WithHandle under the barrier: %v", err)
	}
	if first != "original" || second != "derivative" {
		t.Fatalf("streams read %q and %q", first, second)
	}
	if a.admits != 1 || a.release != 1 {
		t.Fatalf("one handle, two streams: %d admissions, %d releases", a.admits, a.release)
	}
	if !heldDuringSecond {
		t.Fatal("the handle was released before its second Stream")
	}
	a.g.Wait(wait.Shutdown.Start(c))
	if e, err := a.out.Take(wait.TryOnly.Start(c)); err != nil || e != nil {
		t.Fatalf("drain after the handle closed: %v (%v)", e, err)
	}
	if err := reads.WithStream(f.Repo, orig, func(io.ReadSeeker, int64, int64) error { return nil }); !errors.Is(err, repofs.ErrBusy) {
		t.Fatalf("a new handle under the drained barrier: %v", err)
	}
	a.b.Leave()
	if err := reads.WithStream(f.Repo, orig, func(io.ReadSeeker, int64, int64) error { return nil }); err != nil {
		t.Fatalf("a new handle after Leave: %v", err)
	}
}

// A cancelled deadline takes no key, even a free one, and leaves the
// Coordinator idle (finding 2; legacy acquire refused an ended context first).
func TestCancelledLifecycleDeadlineTakesNothing(t *testing.T) {
	co, c := fixture()
	r := ids(1)[0]
	dl, cancel := wait.Lease.Start(c).WithCancel()
	cancel()
	l, err := co.AcquireLifecycle(dl, Spec{Location: homeLocation, Repositories: []id.ID{r}})
	if l != nil || !errors.Is(err, ErrBusy) || !errors.Is(err, wait.ErrCancelled) {
		t.Fatalf("a cancelled deadline: %v, %v", l, err)
	}
	if n := cell.Do(co.st, func(s *state) int { return s.leaseCount() }); n != 0 {
		t.Fatalf("a refused acquire left %d lease keys", n)
	}
	mustLease(t, co, c, Spec{Location: homeLocation, LocationExclusive: true, Repositories: []id.ID{r}}).Release()
	if _, err := co.Quiesce(wait.TryOnly.Start(c)); err != nil {
		t.Fatalf("Quiesce after a refused acquire: %v", err)
	}
}
