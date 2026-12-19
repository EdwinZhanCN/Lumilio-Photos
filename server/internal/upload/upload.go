// Package upload is the pure domain of an upload (DESIGN 5.4, 6.4, 6.9,
// INV-12, INV-13): the four state tables of upload-session, upload-chunk,
// repository-staging-commit and upload-operation-status, the one function that
// produces the API status of an accepted upload (OperationStatus, I-7), and the
// decisions the store and the ops of the unit take along those tables: whether
// a session resumes, restores, is returned or is refused; which chunks a
// restored manifest keeps; when a session expires; whether the staging sweep
// may remove a directory; what a quarantine verdict becomes.
//
// It touches no file, no clock, no lock and no database. The staging commits
// live in upload/store (the only writer of repository_staging_commits); the
// sessions and the chunk list live in the cell ops.Sessions of upload/ops,
// built later (upload-svc); the manifest format is repofs.UploadManifest.
package upload

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"time"

	"lumilio.dev/server/internal/kernel/table"
)

// Timing of the old server, kept as it was (legacy: ingest/upload/service.go:89,
// 717-728, 748). They are values, not behaviour: the clock and the loops that
// read them belong to upload-svc.
const (
	// SessionIdleTimeout is how long a session may be idle before it expires.
	SessionIdleTimeout = 30 * time.Minute
	// ExpiryEvery is the period of the expiry check.
	ExpiryEvery = 5 * time.Minute
	// SweepEvery is the period of the staging sweep.
	SweepEvery = 30 * time.Minute
	// StagingMaxAge is how old the newest file of an unowned staging directory
	// must be before the sweep removes it.
	StagingMaxAge = time.Hour
)

var (
	// ErrTarget is a decision asked for a state the cell does not take; it is a
	// defect of the caller, not a refusal of the table.
	ErrTarget = errors.New("upload: the cell does not take that state")
	// ErrInvalid is a request that is not well formed.
	ErrInvalid = errors.New("upload: invalid request")
)

// decide is the one step of a decision along a table (DESIGN 5.3): the state
// want when the cell names it. A guard that refuses (refuse non-nil) is a
// refusal the cell must allow; the table's own refusal joins it. A decision for
// an outcome the cell does not name is ErrTarget.
func decide[S, E comparable](t *table.Table[S, E], from S, ev E, want S, refuse error) (S, error) {
	outs, refusal := t.Step(from, ev)
	if refuse != nil {
		if refusal == nil {
			return from, fmt.Errorf("%w: %v x %v does not refuse (%w)", ErrTarget, from, ev, refuse)
		}
		return from, fmt.Errorf("%w: %w", refuse, refusal)
	}
	for _, o := range outs {
		if o.Kind == table.To && o.State == want {
			return want, nil
		}
	}
	if refusal != nil {
		return from, refusal
	}
	return from, fmt.Errorf("%w: %v x %v, wanted %v", ErrTarget, from, ev, want)
}

// after is the one step of an event whose cell has one outcome (DESIGN 5.3):
// the one state the cell names. A cell that refuses and names no state answers
// its refusal; a cell that names several states, or none but a deletion, is
// ErrTarget, because the caller must name the one it took (Take).
func after[S cmp.Ordered, E comparable](t *table.Table[S, E], from S, ev E) (S, error) {
	outs, refusal := t.Step(from, ev)
	var states []S
	for _, o := range outs {
		if o.Kind == table.To {
			states = append(states, o.State)
		}
	}
	slices.Sort(states)
	states = slices.Compact(states)
	if len(states) == 1 {
		return states[0], nil
	}
	if refusal != nil && len(outs) == 0 {
		return from, refusal
	}
	return from, fmt.Errorf("%w: %v x %v names %d outcomes", ErrTarget, from, ev, len(outs))
}

// Take asks a table whether event ev is taken in state from and leads to state
// to: the link DESIGN 5.3 asks of every function that changes a state. The
// error is the table's *table.Refusal when the cell refuses and has no such
// outcome.
func Take[S, E comparable](t *table.Table[S, E], from S, ev E, to S) error {
	_, err := decide(t, from, ev, to, nil)
	return err
}

// Refused reports whether err is a refusal of a cell.
func Refused(err error) bool {
	var r *table.Refusal
	return errors.As(err, &r)
}
