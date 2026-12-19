package projection

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"lumilio.dev/server/internal/event"
	"lumilio.dev/server/internal/kernel/owner"
)

// The delivery of one owner's projection (legacy: jobs.RebuildProjectionBatchArgs
// with ProjectionKind "event"). The kind and the group are the old ones: the
// processing monitor reads the stage "Events" from them.
const (
	DeliveryKind  = "rebuild_projection_batch"
	DeliveryGroup = "event"
)

// ProjectionKey names what one delivery computes: the owner's projection at a
// source revision and a projection version of the pipeline row. Two deliveries
// with equal keys are one (queue-job E1).
type ProjectionKey struct {
	Owner   owner.UserID
	Source  uint64
	Version uint64
}

// wire is the old canonical argument document, in the old field order.
type wire struct {
	ProjectionKind    string `json:"projectionKind"`
	Scope             string `json:"scope"`
	SourceRevision    uint64 `json:"sourceRevision"`
	ProjectionVersion uint64 `json:"projectionVersion"`
}

// Encode is the delivery's Key.
func (k ProjectionKey) Encode() string {
	b, _ := json.Marshal(wire{DeliveryGroup, strconv.FormatInt(int64(k.Owner), 10), k.Source, k.Version})
	return string(b)
}

// ParseProjectionKey reads a Key made by Encode. A key of another projection
// kind, or with a missing revision, is refused with event.ErrInvalid.
func ParseProjectionKey(s string) (ProjectionKey, error) {
	var w wire
	if err := json.Unmarshal([]byte(s), &w); err != nil {
		return ProjectionKey{}, fmt.Errorf("%w: projection key: %w", event.ErrInvalid, err)
	}
	u, err := strconv.ParseInt(w.Scope, 10, 64)
	if err != nil || u <= 0 || w.ProjectionKind != DeliveryGroup || w.SourceRevision == 0 || w.ProjectionVersion == 0 {
		return ProjectionKey{}, fmt.Errorf("%w: projection key %q", event.ErrInvalid, s)
	}
	return ProjectionKey{owner.UserID(u), w.SourceRevision, w.ProjectionVersion}, nil
}

// Admission is what a delivery does with the facts it read.
type Admission int

const (
	// Compute: the delivery is the row's current one; plan and commit.
	Compute Admission = iota + 1
	// AlreadyApplied: the row is applied; there is nothing to do (Duplicate).
	AlreadyApplied
	// Superseded: the row, the owner's revision or the pause moved on since
	// the delivery was derived; nothing is written (Stale).
	Superseded
)

func (a Admission) String() string {
	switch a {
	case Compute:
		return "compute"
	case AlreadyApplied:
		return "already-applied"
	case Superseded:
		return "superseded"
	}
	return fmt.Sprintf("admission(%d)", int(a))
}

// Admit is the comparison a delivery makes with the catalog before it plans
// (queue-job E12; legacy: catalog_handlers.go:589-618 and service.go:574-579):
// the pipeline row must still be at the key's (source, version) and not
// applied (commit-matching / commit-mismatch), the owner's rebuilds must not be
// paused (publish-attempt) and the owner's source revision must still be the
// key's (INV-22). Every path, the ones that write nothing too, goes through the
// cell of its event. The due predicate of compose.Due reads the same facts
// (DESIGN 7.3, amendment 440).
func Admit(pipe *event.Pipeline, owner *event.OwnerState, key ProjectionKey) (Admission, error) {
	out, _, err := event.DecideCommit(pipe, key.Source, key.Version)
	if err != nil {
		return 0, err
	}
	switch out {
	case event.CommitStale:
		return Superseded, nil
	case event.CommitDuplicate:
		return AlreadyApplied, nil
	case event.CommitApplied:
	}
	found, paused, source := owner != nil, owner != nil && owner.Paused, uint64(0)
	if owner != nil {
		source = owner.SourceRevision
	}
	_, err = event.DecidePublishAttempt(event.PauseOf(found, paused))
	if err == nil {
		_, err = event.DecidePublishRevision(source, key.Source)
	}
	switch {
	case errors.Is(err, event.ErrPaused), errors.Is(err, event.ErrStaleRevision):
		if _, err := event.DecideCommitRejected(pipe); err != nil {
			return 0, err
		}
		return Superseded, nil
	case err != nil:
		return 0, err
	}
	return Compute, nil
}
