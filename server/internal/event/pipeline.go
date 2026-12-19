package event

import (
	"fmt"
	"time"
)

// Priority is event_projection_pipeline_state.priority: the delivery class of
// the projection (legacy: work/qos; a lower value is considered first).
type Priority int

// The priorities.
const (
	PriorityInteractive Priority = 1
	PriorityBackground  Priority = 2
	PriorityMaintenance Priority = 3
)

// Valid reports a priority of the closed set.
func (p Priority) Valid() bool { return p >= PriorityInteractive && p <= PriorityMaintenance }

// Pipeline is one row of event_projection_pipeline_state. A row is pending
// while Source > Applied and it holds no terminal error.
type Pipeline struct {
	Source  uint64
	Version uint64
	Applied uint64
	// Priority of the next delivery.
	Priority Priority
	// Cursor is a paging position of the projection; "" is NULL.
	Cursor string
	// TerminalError is "" until a terminal failure was recorded.
	TerminalError string
	UpdatedAt     time.Time
}

// PipelineOf is the state of a row; nil is Absent.
func PipelineOf(p *Pipeline) PipelineState {
	switch {
	case p == nil:
		return PipeAbsent
	case p.Applied >= p.Source:
		return PipeApplied
	case p.TerminalError != "":
		return PipeTerminalFailed
	}
	return PipePending
}

// Due is event scheduler-pass: only a pending row is derived (scheduler.go:306).
func (p Pipeline) Due() bool { return PipelineOf(&p) == PipePending }

// Request is the row after the upsert of RequestEventProjectionTx for ev
// (legacy: work/pipeline/catalog.go:150-162): the source revision is the
// larger of the stored and the requested, the projection version moves on, a
// forced request restarts the projection (applied 0, no cursor), the priority
// is the more urgent while work is pending and the request's otherwise, and a
// terminal error is cleared. ev is fact-changed, rebuild-requested (forced and
// interactive), resume-unpaused or retry-failed. prev is nil for no row.
//
// An unforced resume-unpaused request from applied at a revision that is not newer leaves the
// state applied (G7); the row is still rewritten, as the old upsert did.
func Request(prev *Pipeline, ev PipelineEvent, source uint64, now time.Time) (Pipeline, PipelineState, error) {
	force := false
	switch ev {
	case PipeOnRebuildRequested:
		force = true
	case PipeOnFactChanged, PipeOnResumeUnpaused, PipeOnRetryFailed:
	case PipeOnSchedulerPass, PipeOnCommitMatching, PipeOnCommitMismatch, PipeOnCommitRejected,
		PipeOnTerminalFailure, PipeOnJobExhausted, PipeOnRestart, PipeOnTimeout:
		return Pipeline{}, "", fmt.Errorf("%w: %v is not a request", ErrInvalid, ev)
	default:
		return Pipeline{}, "", fmt.Errorf("%w: %v is not a request", ErrInvalid, ev)
	}
	if source == 0 {
		return Pipeline{}, "", fmt.Errorf("%w: a projection request names a source revision", ErrInvalid)
	}
	prio := PriorityBackground
	if force {
		prio = PriorityInteractive
	}
	from := PipelineOf(prev)
	next := Pipeline{Source: source, Version: 1, Priority: prio, UpdatedAt: now}
	if prev != nil {
		next = *prev
		next.Source = max(prev.Source, source)
		next.Version = prev.Version + 1
		if force {
			next.Applied, next.Cursor = 0, ""
		}
		if prev.Source > prev.Applied {
			next.Priority = min(prev.Priority, prio)
		} else {
			next.Priority = prio
		}
		next.TerminalError = ""
		next.UpdatedAt = now
	}
	want := PipelineOf(&next)
	if from == PipeApplied && want == PipeApplied && ev == PipeOnResumeUnpaused {
		return next, PipeApplied, nil
	}
	to, _, err := take(PipelineTable, from, ev, want)
	if err != nil {
		return Pipeline{}, from, err
	}
	return next, to, nil
}

// CommitOutcome is what a projection commit did, as the old coordinator
// reported it (catalog_handlers.go:596-617).
type CommitOutcome int

const (
	// CommitApplied: the row matched and is now applied.
	CommitApplied CommitOutcome = iota + 1
	// CommitDuplicate: the row was already applied; nothing is written.
	CommitDuplicate
	// CommitStale: no row, or the row's source revision or projection version
	// moved on, or the publish was refused as stale; nothing is written.
	CommitStale
)

func (o CommitOutcome) String() string {
	switch o {
	case CommitApplied:
		return "applied"
	case CommitDuplicate:
		return "duplicate"
	case CommitStale:
		return "stale"
	}
	return fmt.Sprintf("commit(%d)", int(o))
}

// DecideCommit is events commit-matching and commit-mismatch: a projection
// computed at (source, version) commits against the row. A row that is gone or
// has moved on is Stale; one that is applied is a Duplicate; otherwise the row
// becomes applied at its source revision (clearing a terminal error).
func DecideCommit(prev *Pipeline, source, version uint64) (CommitOutcome, PipelineState, error) {
	from := PipelineOf(prev)
	if prev == nil || prev.Source != source || prev.Version != version {
		to, _, err := take(PipelineTable, from, PipeOnCommitMismatch, from)
		if from == PipeAbsent {
			return CommitStale, from, nil // the cell refuses: no row (OutcomeStale)
		}
		return CommitStale, to, err
	}
	if from == PipeApplied {
		to, _, err := take(PipelineTable, from, PipeOnCommitMatching, PipeApplied)
		return CommitDuplicate, to, err
	}
	to, _, err := take(PipelineTable, from, PipeOnCommitMatching, PipeApplied)
	if err != nil {
		return 0, from, err
	}
	return CommitApplied, to, nil
}

// DecideTerminalFailure is event terminal-failure on the owner's row prev
// for a delivery derived at (source, version). A row that is pending, or
// already terminal-failed, at that revision and version records the error
// (write). A row whose revision or version moved since the delivery takes
// the cell's -> s and writes nothing (OutcomeDuplicate,
// catalog_handlers.go:416, 435-438; amendment 495); an applied or absent row
// refuses.
func DecideTerminalFailure(prev *Pipeline, source, version uint64, msg string) (to PipelineState, write bool, err error) {
	from := PipelineOf(prev)
	if msg == "" || source == 0 || version == 0 {
		return from, false, fmt.Errorf("%w: a terminal failure names a revision, a version and an error", ErrInvalid)
	}
	moved := prev != nil && (prev.Source != source || prev.Version != version)
	want := PipeTerminalFailed
	if moved {
		want = from
	}
	to, _, err = take(PipelineTable, from, PipeOnTerminalFailure, want)
	return to, err == nil && !moved, err
}

// DecideRetry is event retry-failed on one row: only a terminal-failed row is
// requested again (retry.go:133); every other state refuses.
func DecideRetry(prev *Pipeline) (PipelineState, error) {
	to, _, err := take(PipelineTable, PipelineOf(prev), PipeOnRetryFailed, PipePending)
	return to, err
}
