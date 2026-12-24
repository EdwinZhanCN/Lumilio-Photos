// Package scan is the pure domain of the Repository scan (DESIGN 5.4, INV-40):
// the state table of repository-scan, the decisions of its transitions
// (request, coalescing, start, cancel, finish, failure) and the plan of one
// directory's walk, which says what each catalog row and each name on disk
// become (the A events of repository-entry).
//
// A scan is a row of scan/store (repository_scans) that a turn of scan-svc
// advances. This package decides what a request or a turn does to the facts it
// is given; it touches no file, no clock and no database.
package scan

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/table"
)

var (
	// ErrInvalid is a request that is not well formed: an unknown trigger or a
	// scope that is not a media path (legacy: scanner.go requestTx).
	ErrInvalid = errors.New("scan: invalid request")
	// ErrRepositoryGone is a scan requested for a Repository that does not
	// exist (legacy: scan.ErrRepositoryGone).
	ErrRepositoryGone = errors.New("repository no longer exists")
	// ErrNotFound is a scan that has no row, or none the caller's Repository
	// owns.
	ErrNotFound = errors.New("scan: not found")
	// ErrTarget is a decision asked for a state the cell does not take; it is
	// a defect of the caller, not a refusal of the table.
	ErrTarget = errors.New("scan: the cell does not take that state")
)

// Trigger is why a scan was requested (repository_scans.trigger).
type Trigger string

// Triggers. TriggerStartup is accepted but has no caller (machine file,
// event request).
const (
	TriggerManual   Trigger = "manual"
	TriggerPeriodic Trigger = "periodic"
	TriggerWatcher  Trigger = "watcher"
	TriggerStartup  Trigger = "startup"
	TriggerSettle   Trigger = "settle"
)

// Valid reports a trigger the column allows.
func (t Trigger) Valid() bool {
	switch t {
	case TriggerManual, TriggerPeriodic, TriggerWatcher, TriggerStartup, TriggerSettle:
		return true
	}
	return false
}

// Counters are the progress counters of a scan (the columns seen to errors).
type Counters struct {
	Seen, NewEntries, Changed, Hashed, BytesHashed, Missing, Restored, Moved, Deferred, Errors int64
}

// Add is the sum of two counters.
func (c Counters) Add(o Counters) Counters {
	return Counters{
		Seen: c.Seen + o.Seen, NewEntries: c.NewEntries + o.NewEntries, Changed: c.Changed + o.Changed,
		Hashed: c.Hashed + o.Hashed, BytesHashed: c.BytesHashed + o.BytesHashed, Missing: c.Missing + o.Missing,
		Restored: c.Restored + o.Restored, Moved: c.Moved + o.Moved, Deferred: c.Deferred + o.Deferred,
		Errors: c.Errors + o.Errors,
	}
}

// Empty reports counters that count nothing.
func (c Counters) Empty() bool { return c == Counters{} }

// Valid reports counters the columns allow (none negative).
func (c Counters) Valid() bool {
	return c.Seen >= 0 && c.NewEntries >= 0 && c.Changed >= 0 && c.Hashed >= 0 && c.BytesHashed >= 0 &&
		c.Missing >= 0 && c.Restored >= 0 && c.Moved >= 0 && c.Deferred >= 0 && c.Errors >= 0
}

// Scan is one repository_scans row.
type Scan struct {
	ID         id.ID
	Repository id.ID
	Trigger    Trigger
	// Scope is a relative directory, "" for the whole Repository.
	Scope string
	State ScanState
	// ResumeAfter is the last directory whose diff is committed; nil before
	// the first.
	ResumeAfter *string
	// NotBefore is the earliest start of a queued scan; nil is now.
	NotBefore       *time.Time
	RequestedBy     string
	Counters        Counters
	ErrorCode       string
	CancelRequested bool
	CreatedAt       time.Time
	StartedAt       *time.Time
	FinishedAt      *time.Time
	UpdatedAt       time.Time
}

// Running reports a walking or sweeping scan.
func (s Scan) Running() bool { return s.State == ScanWalking || s.State == ScanSweeping }

// Pending reports a scan that has not ended.
func (s Scan) Pending() bool { return s.State == ScanQueued || s.Running() }

// Error codes a scan ends with.
const (
	// CodeOffline is the error_code of a scan that ended offline.
	CodeOffline = "repository_offline"
	// CodeFailed is the code of a failed scan when its cause names none (the
	// monitoring view's terminal_error default).
	CodeFailed = "repository_scan_failed"
)

// CleanScope trims the slashes around a requested scope and checks that what is
// left is a media path of the Repository (legacy: requestTx, scanner.go:228-233,
// which parses it with layout.ParseMedia): valid UTF-8 with no NUL or
// backslash, not rooted, canonical (no empty, "." or ".." element), every
// element portable (no trailing space or dot, none of `<>:"|?*`, no control
// character, no reserved device name), and not under a name the application
// owns. "" is the whole Repository. The rule is contract/repository-format.md
// 3.4 and 2.6, the one internal/repofs.ParseMedia applies, written again here
// because a pure package may not import repofs.
func CleanScope(scope string) (string, error) {
	scope = strings.Trim(scope, "/")
	if scope == "" {
		return "", nil
	}
	bad := func(why string) (string, error) {
		return "", fmt.Errorf("%w: scope %q: %s", ErrInvalid, scope, why)
	}
	if !utf8.ValidString(scope) || strings.ContainsAny(scope, "\\\x00") || rooted(scope) {
		return bad("not a portable relative path")
	}
	for _, e := range strings.Split(scope, "/") {
		if e == "" || e == "." || e == ".." {
			return bad("an empty or relative element")
		}
		if !portable(e) {
			return bad(fmt.Sprintf("element %q is not portable", e))
		}
	}
	if reserved(scope) {
		return bad("under a name the application owns")
	}
	return scope, nil
}

// rooted reports a drive-letter path (`C:...`); a leading slash was trimmed.
func rooted(p string) bool {
	return len(p) >= 2 && p[1] == ':' && (('a' <= p[0] && p[0] <= 'z') || ('A' <= p[0] && p[0] <= 'Z'))
}

// portable reports an element the Windows naming rules allow, applied on every
// host so a path has one meaning wherever the media moves (repository-format
// 3.4; legacy: layout.isPortableReservedComponent).
func portable(e string) bool {
	if e == "" || strings.HasSuffix(e, " ") || strings.HasSuffix(e, ".") {
		return false
	}
	for _, r := range e {
		if r < 0x20 || strings.ContainsRune(`<>:"|?*`, r) {
			return false
		}
	}
	base, _, _ := strings.Cut(e, ".")
	base = strings.ToUpper(base)
	switch base {
	case "CON", "PRN", "AUX", "NUL":
		return false
	}
	device := len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '1' && base[3] <= '9'
	return !device
}

// reserved reports a relative path that belongs to Lumilio rather than to the
// user's media: the private tree, a marker or its lock, or a temporary name,
// each matched exactly (legacy: storage/layout/classes.go IsReserved; a name
// that merely starts like a marker, `.lumilioroot-old`, is the user's).
func reserved(relative string) bool {
	first, _, _ := strings.Cut(relative, "/")
	switch first {
	case ".lumilio", ".lumiliorepo", ".lumiliorepo.lock", ".lumilioroot", ".lumilioroot.lock":
		return true
	}
	return strings.HasPrefix(first, ".lumilio-tmp-")
}

// CommonAncestor is the deepest directory that contains both scopes; the empty
// scope, the whole Repository, contains every other (legacy: commonAncestor).
func CommonAncestor(left, right string) string {
	if left == "" || right == "" {
		return ""
	}
	a, b := strings.Split(left, "/"), strings.Split(right, "/")
	var shared []string
	for i := 0; i < len(a) && i < len(b) && a[i] == b[i]; i++ {
		shared = append(shared, a[i])
	}
	return strings.Join(shared, "/")
}

// Request is what a request asks: a scope and the earliest start. A zero
// NotBefore, or one that is not after the clock, means now.
type Request struct {
	Trigger     Trigger
	Scope       string
	RequestedBy string
	NotBefore   time.Time
}

// check validates a request and returns it with the scope cleaned. It is read
// only by DecideRequest, so an invalid request is the refusal of the cell it
// meets and nothing decides it outside the table (amendment 503).
func (r Request) check() (Request, error) {
	if !r.Trigger.Valid() {
		return Request{}, fmt.Errorf("%w: unknown scan trigger %q", ErrInvalid, string(r.Trigger))
	}
	scope, err := CleanScope(r.Scope)
	if err != nil {
		return Request{}, err
	}
	r.Scope = scope
	return r, nil
}

// Start is the start time a request records: nil (now) unless it names a time
// after now.
func (r Request) Start(now time.Time) *time.Time {
	if r.NotBefore.IsZero() || !r.NotBefore.After(now) {
		return nil
	}
	t := r.NotBefore
	return &t
}

// DecideRequest is `request` stepped from the row it meets: the Repository's
// queued scan (queued x request, which coalesces) or, when it has none, the
// pseudo-state (none) (insert). from is ScanQueued or ScanNone. The outcome is
// the status the row has after the write: the store binds it, never a constant
// (DESIGN 5.3, amendment 443). Each cell's refusals are its own outcomes
// (amendment 503): an invalid request (an unknown trigger, or a scope that is
// not a media path) is refused, ErrInvalid, in either cell, before anything
// else, as the old requestTx refused it before it read the queued row
// (scanner.go:223-233); a Repository that does not exist is refused,
// ErrRepositoryGone, only from (none) (scanner.go:251-254). repositoryExists is
// read only from (none). It answers the request with its scope cleaned.
func DecideRequest(from ScanState, r Request, repositoryExists bool) (ScanState, Request, error) {
	checked, invalid := r.check()
	if invalid != nil {
		to, err := decide(ScanTable, from, ScanOnRequest, from, invalid)
		return to, Request{}, err
	}
	if from == ScanNone && !repositoryExists {
		to, err := decide(ScanTable, from, ScanOnRequest, from, ErrRepositoryGone)
		return to, Request{}, err
	}
	to, err := decide(ScanTable, from, ScanOnRequest, ScanQueued, nil)
	if err != nil {
		return to, Request{}, err
	}
	return to, checked, nil
}

// Coalesced is the queued scan a request joins: the scope widens to the common
// ancestor and the earlier start wins, a nil start (now) beating any delayed
// one (legacy: scanner.go:239-250). The trigger and requester of the queued
// scan stay.
func Coalesced(queued Scan, req Request, now time.Time) (scope string, notBefore *time.Time) {
	scope = CommonAncestor(queued.Scope, req.Scope)
	notBefore = queued.NotBefore
	if notBefore != nil {
		start := req.Start(now)
		if start == nil || start.Before(*notBefore) {
			notBefore = start
		}
	}
	return scope, notBefore
}

// Due reports whether a queued scan may start at now: it has no start time, or
// the time has come (legacy: walk.go:76-80).
func Due(s Scan, now time.Time) bool { return s.NotBefore == nil || !s.NotBefore.After(now) }

// Refused reports whether err is a refusal of a cell.
func Refused(err error) bool {
	var r *table.Refusal
	return errors.As(err, &r)
}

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

// Take asks a table whether event ev is taken in state from and leads to state
// to: the link DESIGN 5.3 asks of every store function that changes a state
// column.
func Take[S, E comparable](t *table.Table[S, E], from S, ev E, to S) error {
	_, err := decide(t, from, ev, to, nil)
	return err
}

// DecideStart is `start-due` or `start-not-due` for the queued scan of a
// Repository when no scan is running: the scan walks when it is due, and stays
// queued, writing nothing, when it is not.
func DecideStart(s Scan, now time.Time) (ScanState, error) {
	if Due(s, now) {
		return decide(ScanTable, s.State, ScanOnStartDue, ScanWalking, nil)
	}
	return decide(ScanTable, s.State, ScanOnStartNotDue, ScanQueued, nil)
}

// DecideCancel is `cancel-request`: a queued scan ends cancelled at once, a
// running one keeps its status until its next turn reads the flag, and an ended
// one keeps its row as it is.
func DecideCancel(s Scan) (ScanState, error) {
	want := s.State
	if s.State == ScanQueued {
		want = ScanCancelled
	}
	return decide(ScanTable, s.State, ScanOnCancelRequest, want, nil)
}

// DecideRelocate is `relocate`: a Repository reconnect commits its new path.
// A running scan ends cancelled; every other scan keeps its status (the queued
// one is widened by the `request` that follows, not by this event). Legacy:
// repo_relocate_observation.go:40-46; amendment 477.
func DecideRelocate(s Scan) (ScanState, error) {
	want := s.State
	if s.State == ScanWalking || s.State == ScanSweeping {
		want = ScanCancelled
	}
	return decide(ScanTable, s.State, ScanOnRelocate, want, nil)
}

// Outcome is how a turn ends a scan.
type Outcome int

// Outcomes of a finished scan.
const (
	// Done: the walk has no directory left.
	Done Outcome = iota + 1
	// WentOffline: the Repository marker check failed.
	WentOffline
	// Cancelled: the turn read the cancellation flag.
	Cancelled
	// Failed: a non-retryable catalog error (migration/QUESTIONS.md E).
	Failed
	// Errored: any other turn error (a busy Repository, a retryable error):
	// `turn-error` that leaves the scan as it is (queued, walking, sweeping).
	Errored
)

// DecideFinish is the one cell of the event the outcome is, stepped from the
// scan's state, and the state it leads to; DecideEnd takes it after the
// progress of a pending flush. Errored stays in the scan's own state (queued -> queued,
// walking -> walking, sweeping -> sweeping) and writes nothing; a scan that is
// not running refuses (no running turn) as its cell says.
func DecideFinish(s Scan, o Outcome) (ScanState, error) {
	ev := finishEvent(o)
	if ev == "" {
		return s.State, fmt.Errorf("%w: outcome %d", ErrInvalid, o)
	}
	want := s.State
	switch o {
	case Done:
		want = ScanCompleted
	case WentOffline:
		want = ScanOffline
	case Cancelled:
		want = ScanCancelled
	case Failed:
		want = ScanFailed
	case Errored:
		// turn-error that leaves the scan as it is.
	}
	return decide(ScanTable, s.State, ev, want, nil)
}

// Valid reports an outcome a turn can end with.
func (o Outcome) Valid() bool { return o >= Done && o <= Errored }

// Step is one cell taken: the state it is read from, the event, and the state
// it leads to.
type Step struct {
	From  ScanState
	Event ScanEvent
	To    ScanState
}

// DecideEnd is the end of a turn as the cells it takes, in order, one cell one
// step (DESIGN 5.2 item 7; amendment 503). A turn that ends with counters it
// has not committed takes `progress` first, which writes them (from sweeping it
// leaves walking; legacy: finish, walk.go:164-168), and then the outcome's
// event from the state the progress left. Errored is `turn-error` alone: the
// old turn returns its error and writes nothing, its pending counters
// included (walk.go:100-102, 125). An unknown outcome is ErrInvalid before any
// step; a refusal of either step is the answer, and nothing is written.
func DecideEnd(s Scan, o Outcome, pending Counters) ([]Step, error) {
	if !o.Valid() {
		return nil, fmt.Errorf("%w: outcome %d", ErrInvalid, o)
	}
	if !pending.Valid() {
		return nil, fmt.Errorf("%w: negative counters", ErrInvalid)
	}
	var steps []Step
	if o != Errored && !pending.Empty() {
		to, err := DecideProgress(s, false)
		if err != nil {
			return nil, err
		}
		steps = append(steps, Step{From: s.State, Event: ScanOnProgress, To: to})
		s.State = to
	}
	to, err := DecideFinish(s, o)
	if err != nil {
		return nil, err
	}
	return append(steps, Step{From: s.State, Event: finishEvent(o), To: to}), nil
}

// finishEvent is the event an outcome is.
func finishEvent(o Outcome) ScanEvent {
	switch o {
	case Done:
		return ScanOnWalkDone
	case WentOffline:
		return ScanOnOfflineDetected
	case Cancelled:
		return ScanOnCancelHonoured
	case Failed, Errored:
		return ScanOnTurnError
	}
	return ""
}

// ErrorCodeOf is the error_code a finished scan records: offline names it, a
// failure names its cause or CodeFailed, the others none.
func ErrorCodeOf(o Outcome, cause string) string {
	if o == WentOffline {
		return CodeOffline
	}
	if o == Failed && cause == "" {
		return CodeFailed
	}
	if o == Failed {
		return cause
	}
	return ""
}

// DecideProgress is `progress` (a directory's diff committed: the scan walks)
// or `sweep` (a vanished directory's page: it sweeps).
func DecideProgress(s Scan, sweeping bool) (ScanState, error) {
	if sweeping {
		return decide(ScanTable, s.State, ScanOnSweep, ScanSweeping, nil)
	}
	return decide(ScanTable, s.State, ScanOnProgress, ScanWalking, nil)
}

// DecideAbsent steps the (none) cell of ev for a scan that has no row (a
// Repository with no queued or running scan, or a scan id that names nothing):
// the table refuses every event a turn or a command can bring to it, and the
// refusal is the answer, ErrNotFound joined with the cell's refusal. An event
// whose (none) cell takes it is no absent-scan event: ErrTarget.
func DecideAbsent(ev ScanEvent) error {
	if _, refusal := ScanTable.Step(ScanNone, ev); refusal != nil {
		return fmt.Errorf("%w: %w", ErrNotFound, refusal)
	}
	return fmt.Errorf("%w: %v x %v takes the event", ErrTarget, ScanNone, ev)
}

// DecideAbsentProgress is DecideAbsent of `progress` or `sweep`.
func DecideAbsentProgress(sweeping bool) error {
	if sweeping {
		return DecideAbsent(ScanOnSweep)
	}
	return DecideAbsent(ScanOnProgress)
}

// DecideAbsentFinish is DecideAbsent of the event the outcome is.
func DecideAbsentFinish(o Outcome) error {
	if ev := finishEvent(o); ev != "" {
		return DecideAbsent(ev)
	}
	return fmt.Errorf("%w: outcome %d", ErrInvalid, o)
}

// DecideAbsentCancel is DecideAbsent of `cancel-request`: the cancel answers
// not found.
func DecideAbsentCancel() error { return DecideAbsent(ScanOnCancelRequest) }

// DecideAbsentStart is DecideAbsent of `start-due` for a Repository with no
// queued and no running scan: the turn starts nothing.
func DecideAbsentStart() error { return DecideAbsent(ScanOnStartDue) }
