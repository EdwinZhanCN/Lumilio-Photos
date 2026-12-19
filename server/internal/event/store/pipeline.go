package store

import (
	"fmt"

	"lumilio.dev/server/internal/event"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/owner"
)

// Pipeline is the only writer of event_projection_pipeline_state: machine
// event-projection-pipeline. The row is derived and delivered by the work
// unit's scheduler; this type decides what a request, a commit and a terminal
// failure do to it.
type Pipeline struct{}

// Projection is one pending row, as the scheduler reads it (scheduler-pass).
type Projection struct {
	Owner    owner.UserID
	Source   uint64
	Version  uint64
	Priority event.Priority
}

// pipelineOf reads the owner's row; nil is no row.
func pipelineOf(q db.Query, user owner.UserID) (*event.Pipeline, error) {
	r, err := loadPipeline(q, loadPipelineParams{OwnerID: int64(user)})
	if noRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p := event.Pipeline{
		Source: uint64(r.SourceRevision), Version: uint64(r.ProjectionVersion), Applied: uint64(r.AppliedRevision),
		Priority: event.Priority(r.Priority), UpdatedAt: timeOf(r.UpdatedAt),
	}
	if r.Cursor != nil {
		p.Cursor = *r.Cursor
	}
	if r.TerminalError != nil {
		p.TerminalError = *r.TerminalError
	}
	return &p, nil
}

// requestTx is RequestEventProjectionTx: the upsert event.Request computes.
func requestTx(tx db.Tx, user owner.UserID, ev event.PipelineEvent, source uint64) (event.Pipeline, error) {
	prev, err := pipelineOf(tx, user)
	if err != nil {
		return event.Pipeline{}, err
	}
	next, _, err := event.Request(prev, ev, source, tx.Now())
	if err != nil {
		return event.Pipeline{}, err
	}
	err = writePipeline(tx, writePipelineParams{
		OwnerID: int64(user), SourceRevision: int64(next.Source), ProjectionVersion: int64(next.Version),
		AppliedRevision: int64(next.Applied), Priority: int64(next.Priority), Cursor: optString(next.Cursor),
		TerminalError: optString(next.TerminalError), UpdatedAt: micros(next.UpdatedAt),
	})
	if err != nil {
		return event.Pipeline{}, fmt.Errorf("write event projection state: %w", err)
	}
	return next, nil
}

// Get reads the owner's row; nil is no row.
func (Pipeline) Get(scope owner.Scope, user owner.UserID) db.Read[*event.Pipeline] {
	return func(q db.Query) (*event.Pipeline, error) {
		if err := checkOwner(scope, user); err != nil {
			return nil, err
		}
		return pipelineOf(q, user)
	}
}

// Request raises one of the request events (fact-changed, rebuild-requested,
// resume-unpaused, retry-failed) for source. The two compositions of this
// package that raise them (MarkFactsChanged, OwnerState.SetPaused,
// RebuildRuns.Request) and the retry of the processing monitor are its
// callers.
func (Pipeline) Request(scope owner.Scope, user owner.UserID, ev event.PipelineEvent, source uint64) db.Write[event.Pipeline] {
	return func(tx db.Tx) (event.Pipeline, error) {
		if err := checkOwner(scope, user); err != nil {
			return event.Pipeline{}, err
		}
		if ev == event.PipeOnRetryFailed {
			prev, err := pipelineOf(tx, user)
			if err != nil {
				return event.Pipeline{}, err
			}
			if _, err := event.DecideRetry(prev); err != nil {
				return event.Pipeline{}, err
			}
		}
		return requestTx(tx, user, ev, source)
	}
}

// RetryFailed is event retry-failed for at most limit rows of the scope that
// hold a terminal error, lowest owner_id first; each is requested again at its
// own revision, which clears the error (legacy: processing/retry.go:132-157).
// It returns how many rows it requested. A limit below 1 is an error before
// any statement (SQLite reads a negative LIMIT as none).
func (Pipeline) RetryFailed(scope owner.Scope, limit int) db.Write[int] {
	return func(tx db.Tx) (int, error) {
		if limit < 1 {
			return 0, fmt.Errorf("retry failed event projections: limit %d is below 1", limit)
		}
		var scoped *int64
		switch user, one := scope.User(); {
		case one:
			u := int64(user)
			scoped = &u
		case scope.IsEveryone() || scope.IsSystem():
		default:
			return 0, nil
		}
		users, err := ownersOf(failedOwners(tx, failedOwnersParams{OwnerID: scoped, Limit: int64(limit)}))
		if err != nil {
			return 0, err
		}
		for _, u := range users {
			p, err := pipelineOf(tx, u)
			if err != nil {
				return 0, err
			}
			if _, err := event.DecideRetry(p); err != nil {
				return 0, err
			}
			if _, err := requestTx(tx, u, event.PipeOnRetryFailed, p.Source); err != nil {
				return 0, err
			}
		}
		return len(users), nil
	}
}

// Pending lists the rows the scheduler derives: pending ones, whose source
// revision is beyond the applied and which hold no terminal error, most urgent
// first (scheduler.go:306-326).
func (Pipeline) Pending(scope owner.Scope) db.Read[[]Projection] {
	return func(q db.Query) ([]Projection, error) {
		var (
			rows []pendingAllRow
			err  error
		)
		switch user, one := scope.User(); {
		case one:
			var mine []pendingOfOwnerRow
			mine, err = pendingOfOwner(q, pendingOfOwnerParams{OwnerID: int64(user)})
			for _, r := range mine {
				rows = append(rows, pendingAllRow(r))
			}
		case scope.IsEveryone() || scope.IsSystem():
			rows, err = pendingAll(q)
		default:
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		var out []Projection
		for _, r := range rows {
			out = append(out, Projection{
				Owner: owner.UserID(r.OwnerID), Source: uint64(r.SourceRevision), Version: uint64(r.ProjectionVersion),
				Priority: event.Priority(r.Priority),
			})
		}
		return out, nil
	}
}

// Commit is events commit-matching and commit-mismatch for a projection
// computed at (source, version) whose publish the caller has already made in
// this transaction (CommitPublication does both).
func (Pipeline) Commit(scope owner.Scope, user owner.UserID, source, version uint64) db.Write[event.CommitOutcome] {
	return func(tx db.Tx) (event.CommitOutcome, error) {
		if err := checkOwner(scope, user); err != nil {
			return 0, err
		}
		return commitTx(tx, user, source, version)
	}
}

func commitTx(tx db.Tx, user owner.UserID, source, version uint64) (event.CommitOutcome, error) {
	prev, err := pipelineOf(tx, user)
	if err != nil {
		return 0, err
	}
	out, _, err := event.DecideCommit(prev, source, version)
	if err != nil || out != event.CommitApplied {
		return out, err
	}
	n, err := applyProjection(tx, applyProjectionParams{
		AppliedRevision: int64(source), UpdatedAt: micros(tx.Now()), OwnerID: int64(user), ProjectionVersion: int64(version),
	})
	if err != nil {
		return 0, fmt.Errorf("apply event projection: %w", err)
	}
	if n == 0 {
		return event.CommitStale, nil
	}
	return event.CommitApplied, nil
}

// TerminalFailure is event terminal-failure: the row at (source, version) that
// still has work to do records the error. It returns whether it did. A row
// that moved on since the delivery keeps its state and nothing is written
// (OutcomeDuplicate, catalog_handlers.go:435-438; amendment 495); a row that
// is absent or applied refuses and nothing is written.
func (Pipeline) TerminalFailure(scope owner.Scope, user owner.UserID, source, version uint64, msg string) db.Write[bool] {
	return func(tx db.Tx) (bool, error) {
		if err := checkOwner(scope, user); err != nil {
			return false, err
		}
		prev, err := pipelineOf(tx, user)
		if err != nil {
			return false, err
		}
		_, write, err := event.DecideTerminalFailure(prev, source, version, msg)
		if err != nil {
			if event.Refused(err) {
				return false, nil
			}
			return false, err
		}
		if !write {
			return false, nil
		}
		err = recordTerminalFailure(tx, recordTerminalFailureParams{
			TerminalError: &msg, UpdatedAt: micros(tx.Now()), OwnerID: int64(user),
			SourceRevision: int64(source), ProjectionVersion: int64(version),
		})
		if err != nil {
			return false, fmt.Errorf("record event projection failure: %w", err)
		}
		return true, nil
	}
}

// scopeUsers lists the owners of a scope: one (restricted to the owner of a
// user scope) or all (everyone and system); none for any other scope.
func scopeUsers(scope owner.Scope, all func() ([]owner.UserID, error), one func(user int64) ([]owner.UserID, error)) ([]owner.UserID, error) {
	switch user, ok := scope.User(); {
	case ok:
		return one(int64(user))
	case scope.IsEveryone() || scope.IsSystem():
		return all()
	}
	return nil, nil
}

// ownerRow is a row of one column, owner_id: each generated row of an
// owner_id read converts to it.
type ownerRow struct{ OwnerID int64 }

// ownersOf maps the rows of an owner_id read to the owners.
func ownersOf[R allUsersRow | oneUserRow | allRunningOwnersRow | oneRunningOwnerRow | failedOwnersRow](rows []R, err error) ([]owner.UserID, error) {
	if err != nil {
		return nil, err
	}
	var out []owner.UserID
	for _, r := range rows {
		out = append(out, owner.UserID(ownerRow(r).OwnerID))
	}
	return out, nil
}
