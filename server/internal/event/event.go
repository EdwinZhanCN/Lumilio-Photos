// Package event is the pure side of the event unit's core: the four state
// tables of the machines event-status, event-projection-pipeline,
// event-rebuild-pause and event-rebuild-run (DESIGN 5; machine files under
// migration/design/machines), the values their rows hold, and the decisions
// that choose among the outcomes of a cell. The rows live in events,
// event_media_items, event_redirects, event_constraints, event_owner_state,
// event_projection_pipeline_state and event_rebuild_runs, and are written only
// by the types of event/store (DESIGN 6.3, INV-24).
//
// The integrity refusals of the old triggers (legacy migration :2333-2429)
// are the functions DecideMembership, DecideCover, DecideLeaveActive and
// DecideRedirect here; every write path of the store runs them.
package event

import (
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
)

// AlgorithmVersion is the algorithm of the projection that writes an event
// (legacy: event/types.go:5).
const AlgorithmVersion = "events-v1"

// Refusals of the unit that are not cells of a table. A store returns them (or
// a *table.Refusal of a table) and writes nothing.
var (
	// ErrNotFound is an event, media item or run that does not exist or is not
	// active where the command needs an active one (legacy: ErrNotFound,
	// resolver.go; HTTP 404).
	ErrNotFound = errors.New("event: not found")
	// ErrConstraintConflict is a command a constraint of the topology refuses
	// (legacy: ErrConstraintConflict; HTTP 409).
	ErrConstraintConflict = errors.New("event: constraint conflict")
	// ErrWouldBeEmpty is a removal or a move that would leave an event with no
	// member (legacy: service.go:967-972; HTTP 409).
	ErrWouldBeEmpty = errors.New("event: event would be empty")
	// ErrPaused is a publish while the owner's automatic rebuilds are paused
	// (legacy: service.go:574-575; HTTP 409).
	ErrPaused = errors.New("event: rebuild paused")
	// ErrStaleRevision is a publish prepared at a source revision that has
	// moved on (INV-22; legacy: service.go:577-579).
	ErrStaleRevision = errors.New("event: rebuild revision changed")
	// ErrInvalid is a request with a value outside the closed sets.
	ErrInvalid = errors.New("event: invalid request")
	// ErrTarget is a decision asked for a state the cell does not take; it is
	// a programming error of the caller, never a user's refusal.
	ErrTarget = errors.New("event: the cell does not take that state")

	// ErrInactiveTarget is a membership or a cover written on an event that is
	// not active (trigger event_membership_active_insert/_update).
	ErrInactiveTarget = errors.New("event membership requires active owner event")
	// ErrCoverNotMember is a cover that is not a member of its event (triggers
	// event_cover_membership_insert/_update).
	ErrCoverNotMember = errors.New("event cover must be an event member")
	// ErrNotEmpty is an event that would leave active while it still holds
	// members or covers (trigger event_redirect_requires_empty).
	ErrNotEmpty = errors.New("inactive event must have no members and no covers")
	// ErrRedirect is a redirect that is not direct, acyclic and of one owner
	// (triggers event_redirect_integrity_*; INV-24).
	ErrRedirect = errors.New("event redirect integrity")
	// ErrAbsorbed is a merge that names a redirected event as its survivor or
	// as a source; event-svc maps it to event/absorbed (500, BUG(port), B7;
	// legacy: the active-target trigger and the redirect primary key).
	ErrAbsorbed = errors.New("event: the event was absorbed by another")
	// ErrMergeEmpty is a merge whose survivor ends with no member (legacy:
	// service.go:1101-1123 scans a NULL range); event-svc maps it to
	// event/operation-failed (500, BUG(port), B7).
	ErrMergeEmpty = errors.New("event: merge leaves the survivor empty")
)

// StatusOf is the status a status column holds.
func StatusOf(s string) (StatusState, bool) {
	switch st := StatusState(s); st {
	case StatusActive, StatusRedirected, StatusRetired:
		return st, true
	case StatusAbsent:
	}
	return "", false
}

// IsStatus reports a status a row can hold (not Absent).
func IsStatus(s StatusState) bool { _, ok := StatusOf(string(s)); return ok }

// Eligible is the one predicate of what an event may hold: photos, videos and
// live photos. Audio never influences an event (INV-21; legacy:
// `media_kind IN ('photo','video','live_photo')` throughout event/).
func Eligible(k asset.MediaKind) bool {
	return k == asset.KindPhoto || k == asset.KindVideo || k == asset.KindLivePhoto
}

// Event is one row of events.
type Event struct {
	ID     id.ID
	Owner  owner.UserID
	Status StatusState
	// Start and End bound the capture times of the members; Start <= End.
	Start, End time.Time
	Timezone   string // "" is NULL
	// GeneratedTitle is "" when the row holds none. TitleOverride is nil when
	// the user set none; a non-nil empty string is the user's empty title.
	GeneratedTitle string
	TitleOverride  *string
	// GeneratedCover and CoverOverride are the zero id for NULL.
	GeneratedCover id.ID
	CoverOverride  id.ID
	Hidden         bool
	Algorithm      string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// MemberSource says who put a media item in an event.
type MemberSource string

// The member sources.
const (
	SourceAutomatic MemberSource = "automatic"
	SourceUser      MemberSource = "user"
)

// Member is one row of event_media_items.
type Member struct {
	Event    id.ID
	Media    id.ID
	Position int
	Source   MemberSource
	// Evidence is the JSON object the projection explains the assignment with.
	Evidence      string
	DerivationRun id.ID // zero for NULL
	CreatedAt     time.Time
}

// Redirect is one row of event_redirects: the event Old was superseded by the
// active event New of the same owner (INV-24).
type Redirect struct {
	Old, New  id.ID
	Reason    string
	CreatedAt time.Time
}

// Reasons of a redirect row.
const (
	ReasonAutomatic   = "automatic_reconciliation"
	ReasonManualMerge = "manual_merge"
)

// ConstraintKind is event_constraints.kind: the user's corrections the
// projection keeps (legacy: types.go:17-24).
type ConstraintKind string

// The constraint kinds.
const (
	ConstraintInclude    ConstraintKind = "include"
	ConstraintExclude    ConstraintKind = "exclude"
	ConstraintMustLink   ConstraintKind = "must_link"
	ConstraintCannotLink ConstraintKind = "cannot_link"
)

// Constraint is one row of event_constraints. Include and exclude name an
// event and a left media item; must_link and cannot_link name an ordered pair
// (Left < Right) and no event.
type Constraint struct {
	ID    id.ID
	Kind  ConstraintKind
	Event id.ID // zero for the pair kinds
	Left  id.ID
	Right id.ID // zero for include and exclude
}

// CanonicalPair orders two media items the way a pair constraint stores them
// (legacy: canonicalPair, service.go:1141; the text order of the identifiers).
func CanonicalPair(a, b id.ID) (left, right id.ID) {
	if a.String() > b.String() {
		return b, a
	}
	return a, b
}

// take picks the outcome of the cell (from, ev) that is want. A cell that
// refuses and has no such outcome returns its refusal; a cell that leaves the
// state (want == from, and `-> from` is an outcome) is accepted with changed
// false; anything else is a programming error, ErrTarget.
func take[S, E comparable](t *table.Table[S, E], from S, ev E, want S) (to S, changed bool, err error) {
	outs, refusal := t.Step(from, ev)
	stays := false
	for _, o := range outs {
		if o.Kind != table.To {
			continue
		}
		if o.State == want {
			return want, want != from, nil
		}
		stays = stays || o.State == from
	}
	if refusal != nil {
		return from, false, refusal
	}
	if stays {
		return from, false, nil
	}
	return from, false, fmt.Errorf("%w: %s x %v, wanted %v", ErrTarget, fmt.Sprint(from), ev, want)
}
