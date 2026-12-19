// Package states holds the state tables of the work infrastructure (the
// machines queue-job, execution-claim, catalog-scheduler and queue-database)
// and the pure decisions around them: which delivery a worker takes, how a
// delivery's outcome is settled, how long the deriver waits, which waiter the
// governor admits, and the one snapshot of the ledger (DESIGN 5.3, 7.2 to 7.4;
// amendments 175, 251).
package states

import (
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/kernel/table"
)

// The old queue's numbers (legacy: server/internal/work/jobs/macro.go,
// river defaults of server/internal/ingest/queue).
const (
	// QueueMacro is the one queue.
	QueueMacro = "catalog_macro"
	// MaxAttempts is the attempts of one delivery (queue-job E5).
	MaxAttempts = 8
	// SchedulerInterval separates `available` from `scheduled`/`retryable`: a
	// retry sooner than this, or a snooze of at most this, lands in `available`
	// (queue-job E4, E6).
	SchedulerInterval = 5 * time.Second
	// RetentionFinished is how long completed and cancelled counters are kept;
	// RetentionDiscarded how long discarded ones are (DESIGN 7.2).
	RetentionFinished  = 24 * time.Hour
	RetentionDiscarded = 7 * 24 * time.Hour
	// MaxErrorSamples bounds the finished error samples kept per queue.
	MaxErrorSamples = 100
)

// Kinds are the old eight kinds (DESIGN 7.2).
var Kinds = []string{
	"ingest_asset", "analyze_asset", "generate_asset_derivatives", "transcode_media",
	"enrich_asset", "scan_repository_batch", "rebuild_projection_batch", "backup_catalog",
}

// KnownKind says whether kind is one of the closed eight.
func KnownKind(kind string) bool {
	for _, k := range Kinds {
		if k == kind {
			return true
		}
	}
	return false
}

// ProjectionGroups are the closed six projection kinds a
// rebuild_projection_batch delivery is grouped by (DESIGN 7.4 "Routing").
var ProjectionGroups = []string{"event", "location", "location_resolution", "ocr", "asset_sidecar", "asset_reindex"}

// KnownRoute says whether (kind, group) is one of the 13 routes:
// rebuild_projection_batch with one of the six groups, or any other of the
// eight kinds with an empty group.
func KnownRoute(kind, group string) bool {
	if !KnownKind(kind) {
		return false
	}
	if kind != "rebuild_projection_batch" {
		return group == ""
	}
	for _, g := range ProjectionGroups {
		if g == group {
			return true
		}
	}
	return false
}

// Class is the service class of a delivery; a lower value is taken first
// (legacy: server/internal/work/qos).
type Class uint8

const (
	Interactive Class = 1
	Background  Class = 2
	Maintenance Class = 3
)

// Valid says whether c is one of the three classes.
func (c Class) Valid() bool { return c >= Interactive && c <= Maintenance }

func (c Class) String() string {
	switch c {
	case Interactive:
		return "interactive"
	case Background:
		return "background"
	case Maintenance:
		return "maintenance"
	default:
		return "unknown"
	}
}

// Active says whether a delivery in state s is active for uniqueness: the
// states in which an insert of equal kind and arguments is a no-op
// (legacy: jobs/types.go activeUniqueStates; queue-job E1).
func (s JobState) Active() bool {
	return s == JobAvailable || s == JobScheduled || s == JobRunning || s == JobRetryable || s == JobPending
}

// Terminal says whether s is a finished delivery.
func (s JobState) Terminal() bool {
	return s == JobCompleted || s == JobDiscarded || s == JobCancelled
}

// JobStep checks one move of the ledger against the table of queue-job: it
// returns nil when the event is taken in state from and to is among the
// outcomes of its cell. A refusal, or a target the cell does not name, is an
// error and the ledger must not make the move (DESIGN 5.3).
func JobStep(from JobState, ev JobEvent, to JobState) error {
	outcomes, refusal := JobTable.Step(from, ev)
	if len(outcomes) == 0 && refusal != nil {
		return refusal
	}
	for _, o := range outcomes {
		if o.Kind == table.To && o.State == to {
			return nil
		}
	}
	return fmt.Errorf("queue-job: event %q in state %q does not lead to %q", ev, from, to)
}

// JobFetch steps E2 for a delivery in st: a due one must have `-> running`
// among the cell's outcomes, one not yet due must have the cell's refusal
// (`not yet due`: available, scheduled, retryable; amendments 001, 136, 490).
// A take that passes over a delivery writes nothing and still goes through
// the table (DESIGN 5.3, amendment 441).
func JobFetch(st JobState, due bool) error {
	if due {
		return JobStep(st, JobE2Fetch, JobRunning)
	}
	_, ref := JobTable.Step(st, JobE2Fetch)
	var r *table.Refusal
	if !errors.As(ref, &r) || r.Reason != NotYetDue {
		return fmt.Errorf("queue-job: E2 in %q cannot refuse a delivery not yet due", st)
	}
	return nil
}

// NotYetDue is the reason of the E2 refusal of a delivery whose not-before
// instant is ahead (queue-job available, scheduled, retryable x E2).
const NotYetDue = "not yet due"

// FinishedSinceMark is the reason of the E1 refusal of an item whose key's
// delivery finished after the inserting pass took its mark (queue-job
// completed, discarded, cancelled x E1; DESIGN 7.2, amendment 550).
const FinishedSinceMark = "finished since the pass's mark"

// JobInsertFinished steps E1 for an item whose key's delivery finished in st
// after the pass's mark: the cell must have the refusal FinishedSinceMark. The
// item is not inserted; a pass begun after the finish inserts it.
func JobInsertFinished(st JobState) error {
	_, ref := JobTable.Step(st, JobE1DeriveInsert)
	var r *table.Refusal
	if !errors.As(ref, &r) || r.Reason != FinishedSinceMark {
		return fmt.Errorf("queue-job: E1 in %q cannot refuse a key finished since the pass's mark", st)
	}
	return nil
}

// Insert is one delivery a deriver asks for: the kind and the unique
// arguments decide whether it is new (queue-job E1).
type Insert struct {
	Kind string
	// Key is the canonical form of the arguments; with Kind it is the
	// delivery's identity.
	Key string
	// Group is the projection kind of a rebuild_projection_batch delivery
	// and empty otherwise (the old deliveries read grouped by it).
	Group string
	// Priority is the service class; Rank orders deliveries of one class,
	// lower first (pipeline.Priority: every first analyze is rank 0).
	Priority Class
	Rank     int
	// NotBefore is the instant before which the delivery is not taken; the
	// zero time is none.
	NotBefore time.Time
}

// Identity is the unique key of a delivery.
func (i Insert) Identity() string { return i.Kind + "\x00" + i.Key }

// Candidate is what the take decision reads of one delivery.
type Candidate struct {
	Seq       uint64
	State     JobState
	Priority  Class
	Rank      int
	NotBefore time.Time // zero: none
}

// Due says whether the delivery may be taken at now: available, scheduled
// and retryable deliveries whose not-before instant (if any) has passed
// (queue-job E2; amendments 001, 136).
func (c Candidate) Due(now time.Time) bool {
	if c.State != JobAvailable && c.State != JobScheduled && c.State != JobRetryable {
		return false
	}
	return c.NotBefore.IsZero() || !c.NotBefore.After(now)
}

// Take is the answer of the take decision (DESIGN 7.4 W3): a delivery, or
// the earliest instant at which a delivery that is not yet due becomes due.
type Take struct {
	Found bool
	Seq   uint64
	// Wake is meaningful when !Found and HasWake.
	Wake    time.Time
	HasWake bool
	// Violations counts the candidates skipped because their E2 step is not
	// a cell of queue-job (JobFetch); the caller counts them as table
	// violations.
	Violations int
}

// DecideTake chooses the next delivery: among the due ones the lowest
// (Priority, Rank, Seq) (INV-71); when none is due, the earliest not-before
// instant of the others. Every candidate it considers is stepped through
// E2 (JobFetch); one whose step fails is skipped and counted in Violations.
func DecideTake(now time.Time, cands []Candidate) Take {
	var best *Candidate
	var wake time.Time
	hasWake := false
	violations := 0
	for i := range cands {
		c := &cands[i]
		if c.State != JobAvailable && c.State != JobScheduled && c.State != JobRetryable {
			continue
		}
		due := c.Due(now)
		if JobFetch(c.State, due) != nil {
			violations++
			continue
		}
		if due {
			if best == nil || before(*c, *best) {
				best = c
			}
			continue
		}
		if !hasWake || c.NotBefore.Before(wake) {
			wake, hasWake = c.NotBefore, true
		}
	}
	if best != nil {
		return Take{Found: true, Seq: best.Seq, Violations: violations}
	}
	return Take{Wake: wake, HasWake: hasWake, Violations: violations}
}

func before(a, b Candidate) bool {
	if a.Priority != b.Priority {
		return a.Priority < b.Priority
	}
	if a.Rank != b.Rank {
		return a.Rank < b.Rank
	}
	return a.Seq < b.Seq
}

// Result is how a handler ended.
type Result uint8

const (
	// ResultOK: the work was done (E3).
	ResultOK Result = iota + 1
	// ResultError: the handler failed (E4, E5); a panic is an error.
	ResultError
	// ResultTimeout: the delivery's deadline passed (E8).
	ResultTimeout
	// ResultSnooze: the handler asks to be run again after a delay; no
	// attempt is spent (E6).
	ResultSnooze
	// ResultCancel: the handler cancels the delivery (E7).
	ResultCancel
	// ResultStale: the generation this delivery was derived for is no
	// longer wanted (E12).
	ResultStale
)

// Settle is what the ledger does to a running delivery after its handler.
type Settle struct {
	Event JobEvent
	Next  JobState
	// Delay is how long after the settle the delivery may be taken again
	// (zero for none and for terminal states).
	Delay time.Duration
	// Refund is true when the attempt this run counted is given back.
	Refund bool
}

// RetryDelay is the wait before the next attempt after attempt (1-based)
// failed: attempt^4 seconds, River's default policy without its jitter.
// TODO(port): the old policy added up to 10% of random jitter; a delay
// that is a function of the attempt only keeps the ledger deterministic.
func RetryDelay(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	secs := attempt * attempt * attempt * attempt
	return time.Duration(secs) * time.Second
}

// DecideSettle decides the event and the next state of a running delivery
// whose handler ended with r on its attempt-th attempt (1-based), delay being
// the handler's snooze. Every result it returns is a cell of queue-job
// `running`.
func DecideSettle(r Result, attempt int, delay time.Duration) Settle {
	switch r {
	case ResultOK:
		return Settle{Event: JobE3WorkOk, Next: JobCompleted}
	case ResultStale:
		return Settle{Event: JobE12StaleDelivery, Next: JobCompleted}
	case ResultCancel:
		return Settle{Event: JobE7Cancel, Next: JobCancelled}
	case ResultSnooze:
		if delay < 0 {
			delay = 0
		}
		next := JobScheduled
		if delay <= SchedulerInterval { // RV:409-411: only a longer snooze is scheduled (amendment 001)
			next = JobAvailable
		}
		return Settle{Event: JobE6Snooze, Next: next, Delay: delay, Refund: true}
	case ResultTimeout:
		return settleFailure(JobE8Timeout, attempt)
	case ResultError:
		return settleFailure(JobE4WorkErrorAttemptsLeft, attempt)
	default: // anything unknown: the conservative reading is an error
		return settleFailure(JobE4WorkErrorAttemptsLeft, attempt)
	}
}

// settleFailure: discarded on the last attempt (RV:494-498; E5 for an error,
// E8 for a timeout); else the retry delay, available when it is within the
// scheduler interval and retryable beyond it (RV:525-529; amendment 490).
func settleFailure(ev JobEvent, attempt int) Settle {
	if attempt >= MaxAttempts {
		if ev == JobE4WorkErrorAttemptsLeft {
			ev = JobE5WorkErrorLastAttempt
		}
		return Settle{Event: ev, Next: JobDiscarded}
	}
	d := RetryDelay(attempt)
	next := JobRetryable
	if d <= SchedulerInterval {
		next = JobAvailable
	}
	return Settle{Event: ev, Next: next, Delay: d}
}
