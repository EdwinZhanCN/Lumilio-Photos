package app

import (
	"fmt"
	"log/slog"

	"lumilio.dev/server/internal/work/states"
)

// queueDatabase is the machine queue-database of the process (DESIGN 4.3,
// 5.4; migration/design/machines/queue-database.md): who owns the catalog and
// whether the generation's deriver and dispatcher run. internal/app is its
// only writer, and the goroutine of Run owns the value: the lock is taken,
// and every generation is started and shut down, on that goroutine. Every
// change goes through states.GenStep before it is made (DESIGN 5.3; amendment
// 489, "What app-core must step").
type queueDatabase struct {
	state states.GenState
	// hasLock says the process holds the OS lock (E3) rather than running
	// without proof of ownership (E5); it chooses the outcome of
	// closed x E12.
	hasLock bool
	// warning is the claim's answer on a filesystem without locks (E5).
	// open_unproven logs it at every start: once at E5 for the first
	// generation, and at E8 for each generation after a restart, where the
	// cell repeats it (legacy logged it from claimQueueOwnership, once per
	// generation: server/app/app.go:367-373, app/queue_ownership.go:35-38).
	warning string
	// warned says the current generation's start has logged warning.
	warned bool
	log    *slog.Logger
	// stepped, when set, sees every step taken (a test's).
	stepped func(from states.GenState, ev states.GenEvent, to states.GenState)
}

func newQueueDatabase(log *slog.Logger, stepped func(states.GenState, states.GenEvent, states.GenState)) *queueDatabase {
	return &queueDatabase{state: states.GenUnowned, log: log, stepped: stepped}
}

// step takes ev. A refused event leaves the state and returns the refusal.
func (q *queueDatabase) step(ev states.GenEvent) error {
	from := q.state
	to, err := states.GenStep(from, ev, q.hasLock)
	if err != nil {
		return fmt.Errorf("queue-database: %s in %s: %w", ev, from, err)
	}
	q.state = to
	if q.stepped != nil {
		q.stepped(from, ev, to)
	}
	switch {
	case ev == states.GenE12NextGeneration:
		// A new generation starts: its start has not warned yet.
		q.warned = false
	case to == states.GenOpenUnproven && ev == states.GenE5FilesystemWithoutLocks,
		from == states.GenOpenUnproven && ev == states.GenE8StartDispatch:
		// open_unproven "logs a warning at every start": one line per
		// generation start (E5 "warning logged"; E8 "with the warning repeated").
		if !q.warned && q.warning != "" {
			q.warned = true
			q.log.Warn(q.warning)
		}
	}
	return nil
}

// claimed steps the answer of catalog.AcquireProcessLock (legacy:
// server/app/queue_ownership.go:31-41): the lock (E3), a filesystem without
// locks (E5; warning is what the lock's callback was given), or any other
// failure (E4, refused: startup fails). It returns the error Run returns.
func (q *queueDatabase) claimed(lockErr error, warning string) error {
	switch {
	case lockErr != nil:
		// E4 is refused in every row; the claim's own error is what fails
		// startup, and the refusal says nothing more.
		_ = q.step(states.GenE4LockHeldElsewhere)
		return lockErr
	case warning != "":
		q.warning = warning
		return q.step(states.GenE5FilesystemWithoutLocks)
	default:
		q.hasLock = true
		return q.step(states.GenE3ClaimLock)
	}
}

// dispatching reports whether the generation's deriver and dispatcher were
// started and are being stopped: the drain events (E10, E14) are stepped only
// then; a generation that never started dispatch went from owned or
// open_unproven straight to closed at E9.
func (q *queueDatabase) dispatching() bool { return q.state == states.GenDraining }
