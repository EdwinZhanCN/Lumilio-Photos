package store

import (
	"fmt"
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/scan"
)

// Scans is the only writer of repository_scans: machine repository-scan.
type Scans struct{}

// toScan maps a row of repository_scans; every generated row of the full
// column list has scanByIDRow's fields and converts to it.
func toScan(r scanByIDRow) (scan.Scan, error) {
	var (
		s   scan.Scan
		err error
	)
	if s.ID, err = parseID(r.ScanID); err != nil {
		return scan.Scan{}, err
	}
	if s.Repository, err = parseID(r.RepositoryID); err != nil {
		return scan.Scan{}, err
	}
	s.Trigger, s.Scope, s.State = scan.Trigger(r.Trigger), r.ScopePath, scan.ScanState(r.Status)
	s.ResumeAfter = r.ResumeAfterPath
	s.NotBefore = timePtr(r.NotBefore)
	if r.RequestedBy != nil {
		s.RequestedBy = *r.RequestedBy
	}
	s.Counters = scan.Counters{
		Seen: r.Seen, NewEntries: r.NewEntries, Changed: r.Changed, Hashed: r.Hashed, BytesHashed: r.BytesHashed,
		Missing: r.Missing, Restored: r.Restored, Moved: r.Moved, Deferred: r.Deferred, Errors: r.Errors,
	}
	if r.ErrorCode != nil {
		s.ErrorCode = *r.ErrorCode
	}
	s.CancelRequested = r.CancellationRequested != 0
	s.CreatedAt, s.StartedAt, s.FinishedAt, s.UpdatedAt = r.CreatedAt.Time, timePtr(r.StartedAt), timePtr(r.FinishedAt), r.UpdatedAt.Time
	return s, nil
}

// found maps a :one read of a scan: ok is false on db.ErrNoRows.
func found(r scanByIDRow, err error) (scan.Scan, bool, error) {
	if noRows(err) {
		return scan.Scan{}, false, nil
	}
	if err != nil {
		return scan.Scan{}, false, err
	}
	s, err := toScan(r)
	return s, err == nil, err
}

func timePtr(t db.Time) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}

func nullTime(t *time.Time) db.Time {
	if t == nil {
		return db.Time{}
	}
	return micros(*t)
}

func nullString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func byID(q db.Query, sid id.ID) (scan.Scan, bool, error) {
	return found(scanByID(q, scanByIDParams{ScanID: sid.String()}))
}

func running(q db.Query, repository id.ID) (scan.Scan, bool, error) {
	r, err := runningScan(q, runningScanParams{RepositoryID: repository.String()})
	return found(scanByIDRow(r), err)
}

func queued(q db.Query, repository id.ID) (scan.Scan, bool, error) {
	r, err := queuedScan(q, queuedScanParams{RepositoryID: repository.String()})
	return found(scanByIDRow(r), err)
}

// Reads. A Repository's scans are read by its id; a scan is found only under
// the Repository that owns it (legacy: GetScan).

// Get is one scan of a Repository; ErrNotFound when it has none by that id.
func (Scans) Get(repository, scanID id.ID) db.Read[scan.Scan] {
	return func(q db.Query) (scan.Scan, error) {
		s, ok, err := byID(q, scanID)
		if err != nil {
			return scan.Scan{}, err
		}
		if !ok || s.Repository != repository {
			return scan.Scan{}, scan.ErrNotFound
		}
		return s, nil
	}
}

// Latest is the newest scan of a Repository (legacy: GetLatestRepositoryScan);
// ErrNotFound when it has none.
func (Scans) Latest(repository id.ID) db.Read[scan.Scan] {
	return func(q db.Query) (scan.Scan, error) {
		r, err := latestScan(q, latestScanParams{RepositoryID: repository.String()})
		s, ok, err := found(scanByIDRow(r), err)
		if err != nil {
			return scan.Scan{}, err
		}
		if !ok {
			return scan.Scan{}, scan.ErrNotFound
		}
		return s, nil
	}
}

// List is a Repository's scans, newest first.
func (Scans) List(repository id.ID, limit, offset int64) db.Read[[]scan.Scan] {
	return func(q db.Query) ([]scan.Scan, error) {
		if offset < 0 {
			offset = 0
		}
		rows, err := listScans(q, listScansParams{RepositoryID: repository.String(), Limit: limit, Offset: offset})
		if err != nil {
			return nil, err
		}
		out := make([]scan.Scan, 0, len(rows))
		for _, r := range rows {
			s, err := toScan(scanByIDRow(r))
			if err != nil {
				return nil, err
			}
			out = append(out, s)
		}
		return out, nil
	}
}

// Current is the walking or sweeping scan of a Repository and its queued scan,
// each when there is one.
type Current struct {
	Running *scan.Scan
	Queued  *scan.Scan
}

// Current reads the running and the queued scan of a Repository.
func (Scans) Current(repository id.ID) db.Read[Current] {
	return func(q db.Query) (Current, error) { return current(q, repository) }
}

func current(q db.Query, repository id.ID) (Current, error) {
	var c Current
	r, ok, err := running(q, repository)
	if err != nil {
		return c, err
	}
	if ok {
		c.Running = &r
	}
	w, ok, err := queued(q, repository)
	if err != nil {
		return c, err
	}
	if ok {
		c.Queued = &w
	}
	return c, nil
}

// Derivable is the Repositories the scheduler derives a scan delivery for: a
// walking or sweeping scan, or a queued scan that is due at now (legacy:
// scheduler.go:262-269; the Repositories with entries in pending_hash are
// asset/store's read). Ordered by id.
func (Scans) Derivable(now time.Time) db.Read[[]id.ID] {
	return func(q db.Query) ([]id.ID, error) {
		rows, err := derivableScans(q, derivableScansParams{NotBefore: micros(now)})
		if err != nil {
			return nil, err
		}
		var out []id.ID
		for _, r := range rows {
			rid, err := parseID(r.RepositoryID)
			if err != nil {
				return nil, err
			}
			out = append(out, rid)
		}
		return out, nil
	}
}

// NextDeferred is the earliest start time of a queued scan that is not due at
// now, so the next pass need not wait the full interval (legacy:
// GetEarliestDeferredWorkDue); ok is false when there is none.
func (Scans) NextDeferred(now time.Time) db.Read[NextStart] {
	return func(q db.Query) (NextStart, error) {
		r, err := nextDeferredScan(q, nextDeferredScanParams{NotBefore: micros(now)})
		if err != nil {
			return NextStart{}, err
		}
		return NextStart{At: r.NextAt.Time, OK: r.NextAt.Valid}, nil
	}
}

// NextStart is the answer of NextDeferred.
type NextStart struct {
	At time.Time
	OK bool
}

// State is a Repository's monitoring row (the repository_scan_state view).
type State struct {
	Pending       bool
	PendingSince  *time.Time
	TerminalError string
	CompletedAt   *time.Time
	UpdatedAt     time.Time
}

// StateOf reads the monitoring row of a Repository; ErrNotFound when there is
// no such Repository.
func (Scans) StateOf(repository id.ID) db.Read[State] {
	return func(q db.Query) (State, error) {
		r, err := scanStateOf(q, scanStateOfParams{RepositoryID: repository.String()})
		if noRows(err) {
			return State{}, scan.ErrNotFound
		}
		if err != nil {
			return State{}, err
		}
		s := State{Pending: r.Pending != 0, PendingSince: timePtr(r.PendingSince), CompletedAt: timePtr(r.CompletedAt), UpdatedAt: r.UpdatedAt.Time}
		if r.TerminalError != nil {
			s.TerminalError = *r.TerminalError
		}
		return s, nil
	}
}

// Requested is what a request did.
type Requested struct {
	Scan scan.Scan
	// Coalesced: the request joined the Repository's queued scan.
	Coalesced bool
}

// Request is `request`: it queues a scan of the request's scope. At most one
// scan per Repository is queued: a request joins it, widening its scope to the
// common ancestor and keeping the earlier start (a nil start, now, beats any
// delayed one). A running or ended scan is never changed: the request is a new
// queued row beside it. The refusals are the cell's (scan.DecideRequest): an
// invalid request (an unknown trigger, a scope that is not a media path) is
// scan.ErrInvalid and a Repository that does not exist ErrRepositoryGone, each
// with nothing written.
func (Scans) Request(repository id.ID, r scan.Request) db.Write[Requested] {
	return func(tx db.Tx) (Requested, error) { return requestTx(tx, repository, r) }
}

func requestTx(tx db.Tx, repository id.ID, r scan.Request) (Requested, error) {
	now := tx.Now()
	// load: the queued scan the request meets, and the running one it sits
	// beside; the Repository is read only when there is no queued scan.
	cur, err := current(tx, repository)
	if err != nil {
		return Requested{}, err
	}
	from, exists := scan.ScanNone, true
	if cur.Queued != nil {
		from = cur.Queued.State
	} else {
		n, err := repositoryCount(tx, repositoryCountParams{RepoID: repository.String()})
		if err != nil {
			return Requested{}, err
		}
		exists = n.N != 0
	}
	// decide: the cell of the row the request meets, its refusals included.
	to, r, err := scan.DecideRequest(from, r, exists)
	if err != nil {
		return Requested{}, err
	}
	// The running scan beside it is another instance; its cell leaves it as
	// it is (walking x request -> walking), and nothing is written of it.
	if run := cur.Running; run != nil {
		if err := scan.Take(scan.ScanTable, run.State, scan.ScanOnRequest, run.State); err != nil {
			return Requested{}, err
		}
	}
	// apply.
	if q := cur.Queued; q != nil {
		scope, notBefore := scan.Coalesced(*q, r, now)
		n, err := coalesceScan(tx, coalesceScanParams{
			ScanID: q.ID.String(), Status: string(to), ScopePath: scope, NotBefore: nullTime(notBefore), UpdatedAt: micros(now),
		})
		if err != nil {
			return Requested{}, fmt.Errorf("coalesce scan: %w", err)
		}
		if n != 1 {
			return Requested{}, fmt.Errorf("coalesce scan %s: %d rows written", q.ID, n)
		}
		joined, _, err := byID(tx, q.ID)
		return Requested{Scan: joined, Coalesced: true}, err
	}
	sid := tx.NewID()
	if err := insertScan(tx, insertScanParams{
		ScanID: sid.String(), RepositoryID: repository.String(), Trigger: string(r.Trigger), ScopePath: r.Scope,
		Status: string(to), NotBefore: nullTime(r.Start(now)), RequestedBy: nullString(r.RequestedBy), CreatedAt: micros(now),
	}); err != nil {
		return Requested{}, fmt.Errorf("insert scan: %w", err)
	}
	created, _, err := byID(tx, sid)
	return Requested{Scan: created}, err
}

// Begun is what Begin found.
type Begun struct {
	// Scan is the scan the turn walks; nil when the Repository has none to run.
	Scan *scan.Scan
	// Started: the queued scan was started by this call.
	Started bool
	// Wait is the start time of a queued scan that is not due; the turn
	// returns, writing nothing, and the caller wakes then.
	Wait *time.Time
}

// Begin is the start of a turn (legacy: walk.go RunTurn, :68-91): a running
// scan is the turn's; else the queued scan starts when due (`start-due`,
// queued to walking) and waits when not (`start-not-due`, which writes
// nothing). A Repository with neither has nothing to run.
func (Scans) Begin(repository id.ID) db.Write[Begun] {
	return func(tx db.Tx) (Begun, error) {
		cur, err := current(tx, repository)
		if err != nil {
			return Begun{}, err
		}
		if cur.Running != nil {
			// The running scan is the turn's and nothing starts beside it,
			// queued or not: the cell start-due x walking refuses.
			if _, err := scan.DecideStart(scan.Scan{State: cur.Running.State}, tx.Now()); !scan.Refused(err) {
				return Begun{}, fmt.Errorf("start beside a running scan: %w", err)
			}
			return Begun{Scan: cur.Running}, nil
		}
		if cur.Queued == nil {
			// (none) x start-due: no row, the turn starts nothing.
			if err := scan.DecideAbsentStart(); !scan.Refused(err) {
				return Begun{}, fmt.Errorf("start with no scan: %w", err)
			}
			return Begun{}, nil
		}
		q := *cur.Queued
		to, err := scan.DecideStart(q, tx.Now())
		if err != nil {
			return Begun{}, err
		}
		if to == q.State {
			// start-not-due: queued -> queued, nothing written.
			return Begun{Scan: &q, Wait: q.NotBefore}, nil
		}
		n, err := startScan(tx, startScanParams{ScanID: q.ID.String(), Status: string(to), StartedAt: micros(tx.Now())})
		if err != nil {
			return Begun{}, fmt.Errorf("start scan: %w", err)
		}
		if n != 1 {
			return Begun{}, fmt.Errorf("start scan %s: %d rows written", q.ID, n)
		}
		started, _, err := byID(tx, q.ID)
		return Begun{Scan: &started, Started: true}, err
	}
}

// Progress is one commit of a walk's progress.
type Progress struct {
	Scan id.ID
	// Sweeping: a vanished directory's page (`sweep`); else a directory's diff
	// (`progress`, which sets the status walking again).
	Sweeping bool
	// Cursor is the last directory whose diff is committed; nil keeps it.
	Cursor   *string
	Counters scan.Counters
}

// Advance is `progress` or `sweep`: the counters are added, the cursor moves,
// the status is walking or sweeping. A scan that is not running refuses (the
// guard `status IN ('walking','sweeping')`).
func (Scans) Advance(p Progress) db.Write[scan.Scan] {
	return func(tx db.Tx) (scan.Scan, error) { return advance(tx, p) }
}

func advance(tx db.Tx, p Progress) (scan.Scan, error) {
	if !p.Counters.Valid() {
		return scan.Scan{}, fmt.Errorf("%w: negative counters", scan.ErrInvalid)
	}
	cur, ok, err := byID(tx, p.Scan)
	if err != nil {
		return scan.Scan{}, err
	}
	if !ok {
		return scan.Scan{}, scan.DecideAbsentProgress(p.Sweeping)
	}
	to, err := scan.DecideProgress(cur, p.Sweeping)
	if err != nil {
		return scan.Scan{}, err
	}
	return writeProgress(tx, p, to)
}

// writeProgress is the apply of `progress` or `sweep`: the state its cell was
// stepped to, the cursor and the counters.
func writeProgress(tx db.Tx, p Progress, to scan.ScanState) (scan.Scan, error) {
	c := p.Counters
	n, err := advanceScan(tx, advanceScanParams{
		ScanID: p.Scan.String(), Status: string(to), ResumeAfterPath: p.Cursor,
		Seen: c.Seen, NewEntries: c.NewEntries, Changed: c.Changed, Missing: c.Missing, Restored: c.Restored,
		Moved: c.Moved, Deferred: c.Deferred, Errors: c.Errors, UpdatedAt: micros(tx.Now()),
	})
	if err != nil {
		return scan.Scan{}, fmt.Errorf("advance scan: %w", err)
	}
	if n != 1 {
		return scan.Scan{}, fmt.Errorf("advance scan %s: %d rows written", p.Scan, n)
	}
	out, _, err := byID(tx, p.Scan)
	return out, err
}

// Ending is how a turn ends a scan.
type Ending struct {
	Scan    id.ID
	Outcome scan.Outcome
	// Cause is the error_code of a failure; empty gives scan.CodeFailed.
	Cause string
	// Pending are the counters the turn has not yet committed; they are
	// flushed, by the event progress, before the scan ends.
	Pending scan.Counters
	// FollowUp is the settle scan to queue in the same transaction, for a walk
	// that deferred files.
	FollowUp *scan.SettleFollowUp
}

// Finish ends a running scan: `walk-done` (completed), `offline-detected`
// (offline, error_code repository_offline), `cancel-honoured` (cancelled) or
// `turn-error` (failed), in one transaction. Pending counters are written
// first by the event `progress`, its own cell (from sweeping it leaves
// walking), and the outcome's event is then taken from the state that left
// (scan.DecideEnd; amendment 503). A settle follow-up is requested in the same
// transaction. A turn error that leaves the scan as it is (scan.Errored) goes
// through the table and writes nothing, its pending counters included.
func (Scans) Finish(e Ending) db.Write[scan.Scan] {
	return func(tx db.Tx) (scan.Scan, error) {
		cur, ok, err := byID(tx, e.Scan)
		if err != nil {
			return scan.Scan{}, err
		}
		if !ok {
			return scan.Scan{}, scan.DecideAbsentFinish(e.Outcome)
		}
		steps, err := scan.DecideEnd(cur, e.Outcome, e.Pending)
		if err != nil {
			return scan.Scan{}, err
		}
		for _, st := range steps {
			switch {
			case st.Event == scan.ScanOnProgress:
				if cur, err = writeProgress(tx, Progress{Scan: e.Scan, Counters: e.Pending}, st.To); err != nil {
					return scan.Scan{}, err
				}
			case st.To == st.From && e.Outcome == scan.Errored:
				// turn-error that leaves the scan as it is: nothing written.
			default:
				n, err := finishScan(tx, finishScanParams{
					ScanID: e.Scan.String(), Status: string(st.To), ErrorCode: nullString(scan.ErrorCodeOf(e.Outcome, e.Cause)),
					FinishedAt: micros(tx.Now()),
				})
				if err != nil {
					return scan.Scan{}, fmt.Errorf("finish scan: %w", err)
				}
				if n != 1 {
					return scan.Scan{}, fmt.Errorf("finish scan %s: %d rows written", e.Scan, n)
				}
			}
		}
		if e.Outcome == scan.Errored {
			return cur, nil
		}
		if f := e.FollowUp; f != nil {
			if _, err := requestTx(tx, cur.Repository, scan.Request{Trigger: scan.TriggerSettle, Scope: f.Scope, NotBefore: f.NotBefore}); err != nil {
				return scan.Scan{}, fmt.Errorf("queue the settle scan: %w", err)
			}
		}
		out, _, err := byID(tx, e.Scan)
		return out, err
	}
}

// Cancel is `cancel-request`: the flag of a queued or running scan is set, and
// a queued scan ends cancelled in the same transaction. A scan that has ended
// is answered as it is. A scan of another Repository, or none, is ErrNotFound.
func (Scans) Cancel(repository, scanID id.ID) db.Write[scan.Scan] {
	return func(tx db.Tx) (scan.Scan, error) {
		cur, ok, err := byID(tx, scanID)
		if err != nil {
			return scan.Scan{}, err
		}
		if !ok || cur.Repository != repository {
			// (none) x cancel-request: the cancel answers not found.
			return scan.Scan{}, scan.DecideAbsentCancel()
		}
		to, err := scan.DecideCancel(cur)
		if err != nil {
			return scan.Scan{}, err
		}
		if !cur.Pending() {
			// An ended scan x cancel-request: nothing is left to stop.
			return cur, nil
		}
		now := micros(tx.Now())
		if err := requestScanCancellation(tx, requestScanCancellationParams{ScanID: scanID.String(), UpdatedAt: now}); err != nil {
			return scan.Scan{}, fmt.Errorf("request cancellation: %w", err)
		}
		if to != cur.State {
			// queued -> cancelled, in the same transaction.
			n, err := cancelQueuedScan(tx, cancelQueuedScanParams{ScanID: scanID.String(), Status: string(to), FinishedAt: now})
			if err != nil {
				return scan.Scan{}, fmt.Errorf("cancel queued scan: %w", err)
			}
			if n != 1 {
				return scan.Scan{}, fmt.Errorf("cancel queued scan %s: %d rows written", scanID, n)
			}
		}
		out, _, err := byID(tx, scanID)
		return out, err
	}
}

// Relocate is `relocate`: the Repository's new path was committed, and the scan
// it was running ends cancelled with the flag set and finished_at = updated_at
// = now; counters, cursor and error_code are kept. It answers that scan; any
// other row keeps its cell (unchanged, no statement) and a Repository with no
// running scan answers nil, nil. Called inside the cutover's transaction
// (legacy: repo_relocate_observation.go:40-46; amendment 477).
func (Scans) Relocate(repository id.ID) db.Write[*scan.Scan] {
	return func(tx db.Tx) (*scan.Scan, error) {
		cur, ok, err := running(tx, repository)
		if err != nil || !ok {
			return nil, err
		}
		to, err := scan.DecideRelocate(cur)
		if err != nil {
			return nil, err
		}
		n, err := relocateScan(tx, relocateScanParams{ScanID: cur.ID.String(), Status: string(to), FinishedAt: micros(tx.Now())})
		if err != nil {
			return nil, fmt.Errorf("relocate running scan: %w", err)
		}
		if n != 1 {
			return nil, fmt.Errorf("relocate scan %s: %d rows written", cur.ID, n)
		}
		out, _, err := byID(tx, cur.ID)
		if err != nil {
			return nil, err
		}
		return &out, nil
	}
}

// HashCredit is the progress of one hash commit, credited to the Repository's
// latest started scan so the scan's status shows it.
type HashCredit struct {
	Bytes    int64
	Moved    int64
	Restored int64
}

// CreditHash adds a hash commit's progress to the latest scan of the Repository
// that has started (legacy: GetLatestStartedRepositoryScanID,
// AddRepositoryScanHashProgress); false when it has none. Hashing is per entry,
// not per scan, and the old statement has no status guard, so it is no event of
// the machine and changes no state (TODO(port): the machine file has no column
// for it).
func (Scans) CreditHash(repository id.ID, c HashCredit) db.Write[bool] {
	return func(tx db.Tx) (bool, error) { return creditHash(tx, repository, c) }
}

func creditHash(tx db.Tx, repository id.ID, c HashCredit) (bool, error) {
	if c.Bytes < 0 || c.Moved < 0 || c.Restored < 0 {
		return false, fmt.Errorf("%w: negative hash progress", scan.ErrInvalid)
	}
	latest, err := latestStartedScanID(tx, latestStartedScanIDParams{RepositoryID: repository.String()})
	if noRows(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := creditScanHash(tx, creditScanHashParams{
		ScanID: latest.ScanID, BytesHashed: c.Bytes, Moved: c.Moved, Restored: c.Restored, UpdatedAt: micros(tx.Now()),
	}); err != nil {
		return false, fmt.Errorf("credit hash progress: %w", err)
	}
	return true, nil
}
