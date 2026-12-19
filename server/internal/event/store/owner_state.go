package store

import (
	"fmt"

	"lumilio.dev/server/internal/event"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// OwnerState is the only writer of event_owner_state: machine
// event-rebuild-pause (the flag) and, with MarkFactsChanged and Events.Publish,
// the revision fence of INV-22.
type OwnerState struct{}

func ownerStateOf(q db.Query, user owner.UserID) (event.OwnerState, bool, error) {
	r, err := loadOwnerState(q, loadOwnerStateParams{OwnerID: int64(user)})
	if noRows(err) {
		return event.OwnerState{}, false, nil
	}
	if err != nil {
		return event.OwnerState{}, false, err
	}
	return event.OwnerState{
		Paused:            r.AutomaticRebuildPaused != 0,
		Revision:          uint64(r.Revision),
		SourceRevision:    uint64(r.SourceRevision),
		PublishedRevision: uint64(r.PublishedRevision),
	}, true, nil
}

// newOwnerState inserts the row of an owner that has none, with the flag
// paused, the revisions 0 except source, and the algorithm of this build.
func newOwnerState(tx db.Tx, user owner.UserID, paused bool, source uint64) error {
	err := insertOwnerState(tx, insertOwnerStateParams{
		OwnerID: int64(user), ActiveAlgorithmVersion: event.AlgorithmVersion, InitializedAt: micros(tx.Now()),
		AutomaticRebuildPaused: flag(paused), SourceRevision: int64(source),
	})
	if err != nil {
		return fmt.Errorf("insert event owner state: %w", err)
	}
	return nil
}

// Get reads the owner's row; found is false when there is none.
func (OwnerState) Get(scope owner.Scope, user owner.UserID) db.Read[*event.OwnerState] {
	return func(q db.Query) (*event.OwnerState, error) {
		if err := checkOwner(scope, user); err != nil {
			return nil, err
		}
		s, found, err := ownerStateOf(q, user)
		if err != nil || !found {
			return nil, err
		}
		return &s, nil
	}
}

// MarkFactsChanged is event fact-changed, the one factual invalidation of the
// owner's events (legacy: event.MarkEventFactsChangedTx, service.go:44-68): in
// the transaction of the media, stack or metadata change it inserts the row or
// moves source_revision and revision, writes one ledger row of reason and
// requests the projection (event-projection-pipeline fact-changed). It returns
// the new source revision. The purge of an Asset does it through the follower
// event_owner_state_follow_asset_delete instead (followers.tsv).
func MarkFactsChanged(scope owner.Scope, user owner.UserID, reason string) db.Write[uint64] {
	return func(tx db.Tx) (uint64, error) {
		if err := checkOwner(scope, user); err != nil {
			return 0, err
		}
		return markFactsChanged(tx, user, reason)
	}
}

func markFactsChanged(tx db.Tx, user owner.UserID, reason string) (uint64, error) {
	if reason == "" {
		return 0, fmt.Errorf("%w: an invalidation names its reason", event.ErrInvalid)
	}
	st, found, err := ownerStateOf(tx, user)
	if err != nil {
		return 0, err
	}
	if _, err := event.DecideFactChanged(event.PauseOf(found, st.Paused)); err != nil {
		return 0, err
	}
	source := uint64(1)
	if found {
		source = st.SourceRevision + 1
		if err := advanceSourceRevision(tx, advanceSourceRevisionParams{OwnerID: int64(user), UpdatedAt: micros(tx.Now())}); err != nil {
			return 0, fmt.Errorf("advance event source revision: %w", err)
		}
	} else if err := newOwnerState(tx, user, false, 1); err != nil {
		return 0, err
	}
	if err := insertDirty(tx, user, reason, tx.Now().UnixMicro(), tx.Now().UnixMicro()); err != nil {
		return 0, err
	}
	if _, err := requestTx(tx, user, event.PipeOnFactChanged, source); err != nil {
		return 0, fmt.Errorf("request event projection: %w", err)
	}
	return source, nil
}

func insertDirty(tx db.Tx, user owner.UserID, reason string, start, end int64) error {
	err := insertDirtyRange(tx, insertDirtyRangeParams{
		DirtyRangeID: idParam(tx.NewID()), OwnerID: int64(user), RangeStart: start, RangeEnd: end, Reason: reason, CreatedAt: micros(tx.Now()),
	})
	if err != nil {
		return fmt.Errorf("record event invalidation: %w", err)
	}
	return nil
}

// SetPaused is events pause and unpause (PATCH /events/rebuild/state): the row
// is inserted with the flag when there is none, and the flag is written. An
// unpause with pending work (source > published) and no queued or running run
// queues a run and requests the projection, unforced (guard G1; commands.go:
// 228-266). It returns the id of the run it queued, the zero id for none.
func (OwnerState) SetPaused(scope owner.Scope, user owner.UserID, paused bool) db.Write[id.ID] {
	return func(tx db.Tx) (id.ID, error) {
		if err := checkOwner(scope, user); err != nil {
			return id.ID{}, err
		}
		st, found, err := ownerStateOf(tx, user)
		if err != nil {
			return id.ID{}, err
		}
		if _, err := event.DecideSetPaused(event.PauseOf(found, st.Paused), paused); err != nil {
			return id.ID{}, err
		}
		if !found {
			if err := newOwnerState(tx, user, paused, 0); err != nil {
				return id.ID{}, err
			}
		} else if err := setPaused(tx, setPausedParams{OwnerID: int64(user), AutomaticRebuildPaused: flag(paused), UpdatedAt: micros(tx.Now())}); err != nil {
			return id.ID{}, fmt.Errorf("write event rebuild pause: %w", err)
		}
		if paused {
			return id.ID{}, nil
		}
		st.Paused = false
		if !st.Pending() {
			return id.ID{}, nil
		}
		active, err := activeRunsOf(tx, user)
		if err != nil {
			return id.ID{}, err
		}
		// The projection is requested whenever work is pending; only the run
		// insert is guarded by "none queued or running" (commands.go:250-261).
		var rid id.ID
		if event.ResumeNeedsRun(st, len(active)) {
			run, _, err := event.DecideRequestRebuild(event.RunOnResumeUnpaused, event.RunAbsent)
			if err != nil || run != event.RunQueued {
				return id.ID{}, err
			}
			if rid, err = queueRun(tx, user, st.SourceRevision); err != nil {
				return id.ID{}, err
			}
		}
		if _, err := requestTx(tx, user, event.PipeOnResumeUnpaused, st.SourceRevision); err != nil {
			return id.ID{}, err
		}
		return rid, nil
	}
}

// InitializeBackfill is event restart of event-rebuild-pause (startup step 6,
// legacy: Service.InitializeBackfill, service.go:72-118): every user of the
// scope that has no row gets one, flag 0, source revision 1; one that has
// media items also gets a ledger row spanning their capture times and a
// projection request. It returns the users it requested a projection for. A
// row that exists is not touched, the flag included.
func (OwnerState) InitializeBackfill(scope owner.Scope) db.Write[[]owner.UserID] {
	return func(tx db.Tx) ([]owner.UserID, error) {
		users, err := scopeUsers(scope,
			func() ([]owner.UserID, error) { return ownersOf(allUsers(tx)) },
			func(u int64) ([]owner.UserID, error) { return ownersOf(oneUser(tx, oneUserParams{UserID: u})) })
		if err != nil {
			return nil, err
		}
		var queued []owner.UserID
		for _, u := range users {
			st, found, err := ownerStateOf(tx, u)
			if err != nil {
				return nil, err
			}
			from := event.PauseOf(found, st.Paused)
			if to, err := event.DecidePauseRestart(from); err != nil {
				return nil, err
			} else if to == from {
				continue
			}
			o := int64(u)
			span, err := ownerCaptureRange(tx, ownerCaptureRangeParams{OwnerID: &o})
			if err != nil {
				return nil, err
			}
			start, end := span.RangeStart, span.RangeEnd
			if err := newOwnerState(tx, u, false, 1); err != nil {
				return nil, err
			}
			if start != nil && end != nil {
				if err := insertDirty(tx, u, "initial_backfill", *start, *end); err != nil {
					return nil, err
				}
				if _, err := requestTx(tx, u, event.PipeOnFactChanged, 1); err != nil {
					return nil, err
				}
				queued = append(queued, u)
			}
		}
		return queued, nil
	}
}

// RebuildStatus is an owner's event revisions and its latest rebuild runs
// (GET /events/rebuild/status; legacy: commands.go:170-215). An owner whose
// events were never initialized has only AlgorithmVersion.
type RebuildStatus struct {
	Initialized       bool
	AlgorithmVersion  string
	Paused            bool
	Revision          uint64
	SourceRevision    uint64
	PublishedRevision uint64
	PendingRanges     int
	Pending           bool
	QueuedRun         id.ID
	RunningRun        id.ID
	LastSuccessRun    id.ID
	LastFailureRun    id.ID
	LastErrorCode     string
}

// Status reads the owner's status: the row and the most recent run of each
// state among the latest 20.
func (OwnerState) Status(scope owner.Scope, user owner.UserID) db.Read[RebuildStatus] {
	return func(q db.Query) (RebuildStatus, error) {
		if err := checkOwner(scope, user); err != nil {
			return RebuildStatus{}, err
		}
		r, err := rebuildStatus(q, rebuildStatusParams{OwnerID: int64(user)})
		if noRows(err) {
			return RebuildStatus{AlgorithmVersion: event.AlgorithmVersion}, nil
		}
		if err != nil {
			return RebuildStatus{}, err
		}
		s := RebuildStatus{
			Initialized: true, AlgorithmVersion: r.ActiveAlgorithmVersion, Paused: r.AutomaticRebuildPaused != 0,
			Revision: uint64(r.Revision), SourceRevision: uint64(r.SourceRevision), PublishedRevision: uint64(r.PublishedRevision),
			PendingRanges: int(r.PendingRanges),
		}
		s.Pending = s.SourceRevision > s.PublishedRevision
		runs, err := latestRuns(q, latestRunsParams{OwnerID: int64(user)})
		if err != nil {
			return RebuildStatus{}, err
		}
		for _, lr := range runs {
			run, err := parseID(lr.RunID)
			if err != nil {
				return RebuildStatus{}, err
			}
			code := lr.ErrorCode
			switch event.RebuildRunState(lr.State) {
			case event.RunQueued:
				if s.QueuedRun.IsZero() {
					s.QueuedRun = run
				}
			case event.RunRunning:
				if s.RunningRun.IsZero() {
					s.RunningRun = run
				}
			case event.RunSucceeded:
				if s.LastSuccessRun.IsZero() {
					s.LastSuccessRun = run
				}
			case event.RunFailed:
				if s.LastFailureRun.IsZero() {
					s.LastFailureRun, s.LastErrorCode = run, code
				}
			case event.RunAbsent, event.RunStale:
			}
		}
		return s, nil
	}
}
