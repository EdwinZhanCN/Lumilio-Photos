package store

import (
	"fmt"

	"lumilio.dev/server/internal/event"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// RebuildRuns is the only writer of event_rebuild_runs: machine
// event-rebuild-run. A run is queued by a request or an unpause, and completed
// by the publish that reaches its requested revision (Events.Publish).
type RebuildRuns struct{}

// Run is one row of event_rebuild_runs.
type Run struct {
	ID                 id.ID
	Owner              owner.UserID
	State              event.RebuildRunState
	RequestedRevision  uint64
	PublishedRevision  uint64 // 0 until the run succeeded
	EventCount         int
	MemberCount        int
	ErrorCode          string
	RequestedAt        db.Time
	StartedAt, EndedAt db.Time
}

// runRow is a row of event_rebuild_runs as ActiveRuns, LoadRun and
// RunningRuns read it: each generated row converts to it.
type runRow struct {
	RunID             string
	OwnerID           int64
	State             string
	RequestedRevision int64
	PublishedRevision *int64
	RequestedAt       db.Time
	StartedAt         db.Time
	FinishedAt        db.Time
	EventCount        int64
	MemberCount       int64
	ErrorCode         *string
}

// runOf maps a row of event_rebuild_runs to a Run.
func runOf(r runRow) (Run, error) {
	rid, err := parseID(r.RunID)
	if err != nil {
		return Run{}, err
	}
	state, ok := event.RunOf(r.State)
	if !ok {
		return Run{}, fmt.Errorf("event store: run %s has state %q", r.RunID, r.State)
	}
	run := Run{
		ID: rid, Owner: owner.UserID(r.OwnerID), State: state, RequestedRevision: uint64(r.RequestedRevision),
		EventCount: int(r.EventCount), MemberCount: int(r.MemberCount),
		RequestedAt: r.RequestedAt, StartedAt: r.StartedAt, EndedAt: r.FinishedAt,
	}
	if r.PublishedRevision != nil {
		run.PublishedRevision = uint64(*r.PublishedRevision)
	}
	if r.ErrorCode != nil {
		run.ErrorCode = *r.ErrorCode
	}
	return run, nil
}

// runsOf maps the rows of a read of event_rebuild_runs to Runs.
func runsOf[R activeRunsRow | runningRunsRow](rows []R, err error) ([]Run, error) {
	if err != nil {
		return nil, err
	}
	var out []Run
	for _, r := range rows {
		run, err := runOf(runRow(r))
		if err != nil {
			return nil, err
		}
		out = append(out, run)
	}
	return out, nil
}

// activeRunsOf lists the owner's queued or running runs, oldest first.
func activeRunsOf(q db.Query, user owner.UserID) ([]Run, error) {
	return runsOf(activeRuns(q, activeRunsParams{OwnerID: int64(user)}))
}

// queueRun inserts a queued run of the owner at the requested revision.
func queueRun(tx db.Tx, user owner.UserID, requested uint64) (id.ID, error) {
	rid := tx.NewID()
	err := insertRun(tx, insertRunParams{RunID: idParam(rid), OwnerID: int64(user), RequestedRevision: int64(requested), RequestedAt: micros(tx.Now())})
	if err != nil {
		return id.ID{}, fmt.Errorf("insert event rebuild run: %w", err)
	}
	return rid, nil
}

// RebuildRequest is the accepted owner-wide rebuild (event-rebuild-run
// request-rebuild; legacy: RequestRebuild, commands.go:116-151). It inserts the
// owner's row when there is none (init-by-request, source revision 1), reuses a
// queued or running run or inserts a queued one at the owner's source revision,
// and requests the projection, forced. A paused owner's request is accepted:
// the flag is not touched.
type RebuildRequest struct {
	Run               id.ID
	RequestedRevision uint64
	// Created is whether a run row was inserted; false when one was reused.
	Created bool
}

// Request runs the request-rebuild of one owner.
func (RebuildRuns) Request(scope owner.Scope, user owner.UserID) db.Write[RebuildRequest] {
	return func(tx db.Tx) (RebuildRequest, error) {
		if err := checkOwner(scope, user); err != nil {
			return RebuildRequest{}, err
		}
		st, found, err := ownerStateOf(tx, user)
		if err != nil {
			return RebuildRequest{}, err
		}
		if _, err := event.DecideInit(event.PauseOf(found, st.Paused), event.PauseOnInitByRequest); err != nil {
			return RebuildRequest{}, err
		}
		if !found {
			if err := newOwnerState(tx, user, false, 1); err != nil {
				return RebuildRequest{}, err
			}
			st.SourceRevision = 1
		}
		// TODO(port): a row that exists with source revision 0 (a pause or a
		// publish before any fact changed) makes the projection request
		// invalid, as in the old code (commands.go:144 with revision 0); the
		// request is refused with event.ErrInvalid and writes nothing.
		active, err := activeRunsOf(tx, user)
		if err != nil {
			return RebuildRequest{}, err
		}
		cur := event.RunAbsent
		if len(active) > 0 {
			cur = active[0].State
		}
		_, insert, err := event.DecideRequestRebuild(event.RunOnRequestRebuild, cur)
		if err != nil {
			return RebuildRequest{}, err
		}
		out := RebuildRequest{RequestedRevision: st.SourceRevision, Created: insert}
		if insert {
			if out.Run, err = queueRun(tx, user, st.SourceRevision); err != nil {
				return RebuildRequest{}, err
			}
		} else {
			out.Run = active[0].ID
		}
		if _, err := requestTx(tx, user, event.PipeOnRebuildRequested, st.SourceRevision); err != nil {
			return RebuildRequest{}, err
		}
		return out, nil
	}
}

// Get reads a run of the owner; nil is no such run.
func (RebuildRuns) Get(scope owner.Scope, user owner.UserID, run id.ID) db.Read[*Run] {
	return func(q db.Query) (*Run, error) {
		if err := checkOwner(scope, user); err != nil {
			return nil, err
		}
		row, err := loadRun(q, loadRunParams{RunID: idParam(run), OwnerID: int64(user)})
		if noRows(err) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		r, err := runOf(runRow(row))
		if err != nil {
			return nil, err
		}
		return &r, nil
	}
}

// Recover is event restart of event-rebuild-run (startup step 6): a run a dead
// process left running returns to queued, to be derived again (questions.md
// A7, A8). It returns how many it settled. The scope bounds the owners.
func (RebuildRuns) Recover(scope owner.Scope) db.Write[int] {
	return func(tx db.Tx) (int, error) {
		users, err := scopeUsers(scope,
			func() ([]owner.UserID, error) { return ownersOf(allRunningOwners(tx)) },
			func(u int64) ([]owner.UserID, error) {
				return ownersOf(oneRunningOwner(tx, oneRunningOwnerParams{OwnerID: u}))
			})
		if err != nil {
			return 0, err
		}
		n := 0
		for _, u := range users {
			runs, err := runsOf(runningRuns(tx, runningRunsParams{OwnerID: int64(u)}))
			if err != nil {
				return 0, err
			}
			for _, r := range runs {
				to, err := event.DecideRestart(r.State)
				if err != nil {
					return 0, err
				}
				if to == r.State {
					continue
				}
				if err := settleRun(tx, settleRunParams{RunID: idParam(r.ID), State: string(to)}); err != nil {
					return 0, fmt.Errorf("settle event rebuild run: %w", err)
				}
				n++
			}
		}
		return n, nil
	}
}

// completeRuns is event publish-success: every queued or running run of the
// owner with requested_revision <= published succeeds, carrying the counts of
// the publish (service.go:739-745).
func completeRuns(tx db.Tx, user owner.UserID, published uint64, events, members int) error {
	runs, err := activeRunsOf(tx, user)
	if err != nil {
		return err
	}
	for _, r := range runs {
		if r.RequestedRevision > published {
			continue
		}
		to, err := event.DecidePublishSuccess(r.State, r.RequestedRevision, published)
		if err != nil {
			return err
		}
		pub := int64(published)
		if err := completeRun(tx, completeRunParams{
			RunID: idParam(r.ID), State: string(to), PublishedRevision: &pub, FinishedAt: micros(tx.Now()),
			EventCount: int64(events), MemberCount: int64(members),
		}); err != nil {
			return fmt.Errorf("complete event rebuild run: %w", err)
		}
	}
	return nil
}
