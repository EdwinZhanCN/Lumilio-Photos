package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"lumilio.dev/server/internal/catalog/states"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
)

// writerGoroutine is the name of the writer's goroutine on its own group.
const writerGoroutine = "catalog-writer"

// Writer is a handle on the catalog's one writer, on one lane (6.1,
// amendment 413): Catalog.Writer is the foreground lane and Background() the
// same writer on the background lane. Every write of the process is a
// submission to it.
type Writer struct {
	c    *core
	lane states.Lane
}

// Background is the same writer on the background lane. On a background
// handle it is the handle itself.
func (w *Writer) Background() *Writer {
	if w == nil || w.c == nil {
		return w
	}
	return w.c.bg
}

// Changed is this writer's commit signal: raised after every commit that
// changed at least one row (the connection's total-changes count moved across
// the transaction). Both handles return the same signal, and it belongs to
// this writer, so to one Open and one generation (amendment 413).
func (w *Writer) Changed() *wait.Signal { return &w.c.changed }

const (
	phaseQueued = iota
	phaseStarted
	phaseWithdrawn
)

// submission is one Transact call waiting for the writer.
type submission struct {
	run  func(tx *writeTx) (any, error)
	lane states.Lane
	gate *wait.Gate // opened once result and err are final
	// phase is guarded by the cell of the writer.
	phase  int
	result any
	err    error
}

// queues is what the writer's cell holds: the state of the machine
// commit-coordinator, the two lanes and the run of foreground submissions.
type queues struct {
	state  states.State
	lanes  [2][]*submission
	streak int
}

type core struct {
	clock clock.Clock
	pool  *sql.DB
	tc    *txClock

	changed wait.Signal // raised after a commit that changed a row
	wake    wait.Signal // raised when a submission is queued or the writer is stopped
	ready   *wait.Gate  // opened by the run loop once it is running
	group   *run.Group  // the writer's own group (amendment 416)
	q       *cell.Cell[queues]

	// answer is the writer's answer deadline (6.1): the wait of the caller of
	// a started submission. The run loop cancels it as its last act, deferred,
	// so on every way out including a recovered panic.
	answer *wait.Stop
	// launched is set by start before it starts the run loop, on the goroutine
	// of Open, which is the one that stops a writer Open fails to start.
	launched bool
	// Written by the run loop only, read by stop after the join.
	closeErr error
	closed   bool // the write connection was closed (by finish or the loop's exit)
	// beforeReady is a test's hold on the run loop before it opens ready; nil
	// in the server.
	beforeReady func(stop wait.Deadline)

	fg, bg *Writer
}

func newCore(c clock.Clock, pool *sql.DB, tc *txClock) *core {
	k := &core{
		clock:  c,
		pool:   pool,
		tc:     tc,
		ready:  wait.NewGate(),
		group:  run.NewGroup(c),
		answer: wait.NewStop(c),
		q:      cell.New(queues{state: states.Created}),
	}
	k.fg = &Writer{c: k, lane: states.Foreground}
	k.bg = &Writer{c: k, lane: states.Background}
	return k
}

// fire takes event e in the machine; the state changes only along a cell.
func (k *core) fire(e states.Event) error {
	return cell.Do(k.q, func(q *queues) error {
		next, err := states.Step(q.state, e)
		if err == nil {
			q.state = next
		}
		return err
	})
}

// launch is Open's start of the writer: start, and when start fails, the stop
// of the writer and the join of its group, so that no run loop outlives a
// failed Open and the error is the start's joined to the stop's, a panic of the
// run loop included (6.1; amendment 540). The stop and join take the budget of
// the writer's stop and join, Shutdown, as Close's do (6.5 budget table, 8.3;
// amendment 416): the deadline of Open may be the one that start ran out.
func (k *core) launch(dl wait.Deadline) error {
	if err := k.start(dl); err != nil {
		return errors.Join(err, k.stop(wait.Shutdown.Start(k.clock)))
	}
	return nil
}

// start is the event start: the run loop begins on the writer's own group and
// the machine moves to running once the loop has its stop deadline. When it
// fails the run loop may be running, still in created: its stop joins it.
func (k *core) start(dl wait.Deadline) error {
	k.launched = true
	k.group.Go(writerGoroutine, k.loop)
	if err := k.ready.Wait(dl); err != nil {
		return fmt.Errorf("catalog: the writer did not start: %w", err)
	}
	// A loop that a recovered panic ended before this has taken run-loop-exit,
	// and start is refused in stopped (amendment 540).
	if err := k.fire(states.Start); err != nil {
		return fmt.Errorf("catalog: the writer did not start: %w", err)
	}
	return nil
}

// stop is the event stop, then the join of the writer's group within dl. A
// writer whose run loop was never launched has none: it closes its connection
// itself and is stopped at once (amendment 010). A run loop launched by a start
// that failed can be running in created (amendment 540): the stop takes created
// -> stopped, the loop finds the writer stopped and exits through finish and
// its deferred acts, which close the connection exactly once, and the stop
// joins it as Close's does (6.1). After a join, the error is the loop's own
// close error joined to what the group recorded: a panic of the run loop is an
// error of Close (6.1, 8.3; amendment 540).
func (k *core) stop(dl wait.Deadline) error {
	was := cell.Do(k.q, func(q *queues) states.State {
		prev := q.state
		if next, err := states.Step(q.state, states.Stop); err == nil {
			q.state = next
		}
		return prev
	})
	if was == states.Created && !k.launched {
		return k.pool.Close()
	}
	k.wake.Notify()
	if _, err := k.group.Wait(dl); err != nil {
		// The join did not complete, so the writer was running when it ended:
		// name it as it was before the stop could change what is running (8.3).
		running := k.group.Running()
		if len(running) == 0 {
			running = []string{writerGoroutine}
		}
		k.group.Stop()
		return fmt.Errorf("catalog: writer did not stop (still running: %s): %w",
			strings.Join(running, ", "), err)
	}
	return errors.Join(k.closeErr, k.group.Errors())
}

type pick struct {
	s    *submission
	exit bool
}

// take chooses the next submission, or, when the writer is stopping, says to
// exit.
func (k *core) take() pick {
	return cell.Do(k.q, func(q *queues) pick {
		if q.state == states.Stopping || q.state == states.Stopped {
			return pick{exit: true}
		}
		lane, next, ok := states.NextLane(q.streak, len(q.lanes[states.Foreground]) > 0, len(q.lanes[states.Background]) > 0)
		if !ok {
			return pick{}
		}
		q.streak = next
		s := q.lanes[lane][0]
		q.lanes[lane][0] = nil
		q.lanes[lane] = q.lanes[lane][1:]
		s.phase = phaseStarted
		return pick{s: s}
	})
}

// loop is the run loop (commit-coordinator): it takes one submission at a
// time, runs it as one transaction, and on stop finishes: optimize, checkpoint
// and close the write connection. Its last acts are exit's, deferred, so they
// run on every way out, a panic that the writer's group recovers included.
func (k *core) loop(stop wait.Deadline) {
	defer k.exit() // registered first, so it runs after every other deferred call
	// The group's stop is observed between submissions and by finish; a
	// started transaction runs on the answer deadline (6.1, amendment 422).
	ctx, cancel := stop.Context()
	defer cancel()
	txCtx, txCancel := k.answer.Deadline().Context()
	defer txCancel()
	waiter := k.wake.Waiter()
	if k.beforeReady != nil {
		k.beforeReady(stop)
	}
	k.ready.Open()
	for {
		p := k.take()
		if p.exit {
			// Close answers the queued ones before it finishes (6.1); the
			// loop's exit answers any left on every other way out.
			k.answerQueued()
			break
		}
		if p.s == nil {
			if err := waiter.Wait(stop); err != nil {
				// The group was stopped: Close gave up on the join. Stop as if asked.
				_ = k.fire(states.Stop)
			}
			continue
		}
		k.apply(txCtx, p.s)
	}
	k.finish(ctx)
}

// exit is the run loop's deferred last acts, in the order of DESIGN 6.1
// (amendment 540): take run-loop-exit (-> stopped from created, running or
// stopping), answer every submission still queued ErrStopped (none of them
// ran), close the write connection when finish did not, open ready (a start
// waiting on it then finds the machine stopped and is refused), cancel the
// answer deadline (a caller of a started submission left unanswered stops
// waiting).
func (k *core) exit() {
	_ = k.fire(states.RunLoopExit) // refused only in stopped, which it leaves as it is
	k.answerQueued()
	if !k.closed {
		k.closed = true
		if err := k.pool.Close(); err != nil {
			k.closeErr = errors.Join(k.closeErr, fmt.Errorf("close catalog: %w", err))
		}
	}
	k.ready.Open()
	k.answer.Cancel()
}

// answerQueued takes every submission still queued out of its lane and
// answers it ErrStopped: none of them ran. It is called once the machine is
// stopping or stopped, where submit is refused, so nothing is queued after it.
func (k *core) answerQueued() {
	drained := cell.Do(k.q, func(q *queues) []*submission {
		var out []*submission
		for l := range q.lanes {
			out = append(out, q.lanes[l]...)
			q.lanes[l] = nil
		}
		return out
	})
	for _, s := range drained {
		s.err = ErrStopped
		s.gate.Open()
	}
}

// apply runs one submission as one transaction and answers it.
func (k *core) apply(ctx context.Context, s *submission) {
	var changed bool
	s.result, s.err, changed = k.runTx(ctx, s)
	if s.err != nil {
		_ = k.fire(states.BatchError)
	} else {
		_ = k.fire(states.BatchOK)
	}
	if changed {
		k.changed.Notify()
	}
	s.gate.Open()
}

// runTx is BEGIN IMMEDIATE, the body, COMMIT. An error or a panic of the body
// rolls back and is returned as it is (a panic as a *PanicError).
func (k *core) runTx(ctx context.Context, s *submission) (result any, err error, changed bool) {
	now := k.clock.Now().UTC().Truncate(time.Microsecond)
	k.tc.begin(now)
	tx, err := k.pool.BeginTx(ctx, nil)
	if err != nil {
		return nil, err, false
	}
	var open []*rows
	w := &writeTx{query: query{ctx: ctx, q: tx, open: &open}, tx: tx, ctx: ctx, now: now, ids: k.tc.ids}
	defer func() {
		if r := recover(); r != nil {
			closeAll(open)
			_ = tx.Rollback()
			result, err, changed = nil, &PanicError{Value: r}, false
		}
	}()
	before, err := totalChanges(ctx, tx)
	if err != nil {
		_ = tx.Rollback()
		return nil, err, false
	}
	result, err = s.run(w)
	closeAll(open)
	if err != nil {
		_ = tx.Rollback()
		return nil, err, false
	}
	after, err := totalChanges(ctx, tx)
	if err != nil {
		_ = tx.Rollback()
		return nil, err, false
	}
	if err := tx.Commit(); err != nil {
		return nil, err, false
	}
	return result, nil, after != before
}

func totalChanges(ctx context.Context, tx *sql.Tx) (int64, error) {
	var n int64
	err := tx.QueryRowContext(ctx, "SELECT total_changes()").Scan(&n)
	return n, err
}

// finish is the stop of 6.1: optimize and checkpoint (TRUNCATE) after the
// last transaction, then close the write connection. A busy checkpoint is an
// error of Close (amendment 417).
func (k *core) finish(ctx context.Context) {
	var errs []error
	if _, err := k.pool.ExecContext(ctx, "PRAGMA optimize"); err != nil {
		errs = append(errs, fmt.Errorf("optimize catalog: %w", err))
	}
	var busy, logPages, checkpointed int
	if err := k.pool.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &logPages, &checkpointed); err != nil {
		errs = append(errs, fmt.Errorf("checkpoint catalog: %w", err))
	} else if busy != 0 {
		errs = append(errs, fmt.Errorf("checkpoint catalog remained busy: log_pages=%d checkpointed=%d", logPages, checkpointed))
	}
	k.closed = true
	if err := k.pool.Close(); err != nil {
		errs = append(errs, fmt.Errorf("close catalog: %w", err))
	}
	k.closeErr = joinErrors(errs)
}

func joinErrors(errs []error) error {
	switch len(errs) {
	case 0:
		return nil
	case 1:
		return errs[0]
	}
	msgs := make([]string, len(errs))
	for i, e := range errs {
		msgs[i] = e.Error()
	}
	return fmt.Errorf("%s", strings.Join(msgs, "; "))
}

// withdraw takes a submission that has not started out of its lane (the event
// batch-timeout). It reports false when the writer has taken it.
func (k *core) withdraw(s *submission) bool {
	return cell.Do(k.q, func(q *queues) bool {
		if s.phase != phaseQueued {
			return false
		}
		l := q.lanes[s.lane]
		for i, x := range l {
			if x == s {
				q.lanes[s.lane] = append(l[:i:i], l[i+1:]...)
				s.phase = phaseWithdrawn
				if next, err := states.Step(q.state, states.BatchTimeout); err == nil {
					q.state = next
				}
				return true
			}
		}
		return false
	})
}

// enqueue is the event submit.
func (k *core) enqueue(s *submission) error {
	err := cell.Do(k.q, func(q *queues) error {
		if err := states.DecideSubmit(q.state); err != nil {
			return err
		}
		q.lanes[s.lane] = append(q.lanes[s.lane], s)
		return nil
	})
	if err == nil {
		k.wake.Notify()
	}
	return err
}

// Transact runs write as one write transaction on the lane of w: BEGIN
// IMMEDIATE, the body, COMMIT. It waits at most dl while the submission is
// queued: past it the submission is withdrawn and never runs. Once the
// transaction has started it runs to the end and the caller gets its result.
// An error of the body rolls back and is returned as it is. A deadline that
// has already passed is answered its error before the submission is made, in
// every state: it is never queued and takes no event (6.1; legacy:
// server/internal/ingest/commit/coordinator.go:174-176; amendment 540).
func Transact[T any](w *Writer, dl wait.Deadline, write db.Write[T]) (T, error) {
	var zero T
	if err := dl.Err(); err != nil {
		return zero, err
	}
	if w == nil || w.c == nil {
		return zero, ErrNotRunning
	}
	k := w.c
	s := &submission{
		lane: w.lane,
		gate: wait.NewGate(),
		run:  func(tx *writeTx) (any, error) { return write(tx) },
	}
	if err := k.enqueue(s); err != nil {
		return zero, err
	}
	if err := s.gate.Wait(dl); err != nil {
		if k.withdraw(s) {
			return zero, err
		}
		// It started (or was answered): the result is what the caller gets,
		// whatever has happened to the group since; the run loop answers every
		// submission it took, on every way out.
		if err := s.gate.Wait(k.answer.Deadline()); err != nil {
			return zero, errUnanswered
		}
	}
	if s.err != nil {
		return zero, s.err
	}
	if v, ok := s.result.(T); ok {
		return v, nil
	}
	return zero, nil
}

// errUnanswered is what the caller of a started submission gets when the
// writer's run loop exited without answering it (a panic outside the body,
// 6.1). It is neither success nor ErrStopped.
var errUnanswered = errors.New("catalog: the writer's run loop exited before answering a started submission")

// writeTx is the db.Tx of one submission.
type writeTx struct {
	query
	tx  *sql.Tx
	ctx context.Context
	now time.Time
	ids id.Source
}

func (t *writeTx) Exec(stmt string, args ...any) (db.Result, error) {
	bound, err := bind(args)
	if err != nil {
		return nil, err
	}
	return t.tx.ExecContext(t.ctx, stmt, bound...)
}

func (t *writeTx) Now() time.Time { return t.now }

func (t *writeTx) NewID() id.ID { return t.ids.New() }
