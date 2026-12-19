package event

import (
	"errors"
	"fmt"
	"strings"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/table"
)

// The 400 refusals of the cells read and patch-user-state (amendment 545).
// Each is an ErrInvalid.
var (
	// ErrRepositoryInvalid is a repository_id of GET /events/{id} that is not
	// a UUID (legacy: events.go:296-299, :617-628).
	ErrRepositoryInvalid = fmt.Errorf("%w: repository_id is not a UUID", ErrInvalid)
	// ErrBlankTitle is a title override that is blank once trimmed (legacy:
	// events.go:389-392, "empty title").
	ErrBlankTitle = fmt.Errorf("%w: empty title", ErrInvalid)
	// ErrCoverInvalid is a cover that is not a UUID (legacy: events.go:402-404,
	// "invalid cover").
	ErrCoverInvalid = fmt.Errorf("%w: invalid cover", ErrInvalid)
)

// stepRefusal steps (from, ev) and answers the cell's refusal reason, joined
// with cause. It is the step of a refusal decided from a fact that is no state
// of the table (the Event's members, the request), so the refusal is the
// cell's and comes in its order (amendments 505, 508, 545). A cell that does
// not list reason is an error that wraps neither cause nor a refusal.
func stepRefusal(from StatusState, ev StatusEvent, reason string, cause error) error {
	_, err := StatusTable.Step(from, ev)
	var refusal *table.Refusal
	if errors.As(err, &refusal) {
		for _, seg := range strings.Split(refusal.Reason, " ; ") {
			if seg == reason {
				return fmt.Errorf("%w: %w", cause, refusal)
			}
		}
	}
	return fmt.Errorf("event-status: %v x %v lists no refusal %q", from, ev, reason)
}

// resolution is the first refusal of every route that resolves an id (read,
// share, patch-user-state): a row that is absent or retired is its cell's
// refusal; an active row with no displayable member, or a redirected row whose
// target is not active or has none, is the cell's first refusal (legacy:
// resolver.go:139-143, :160-167, :198-204). visible is that fact: for an
// active row, it holds a member of kind photo, video or live_photo; for a
// redirected row, its one hop lands on an active Event that holds one.
func resolution(from StatusState, ev StatusEvent, visible bool) error {
	switch from {
	case StatusActive:
		if !visible {
			return stepRefusal(from, ev, statusNoMemberRefusal, ErrNotFound)
		}
		return nil
	case StatusRedirected:
		if ev == StatusOnPatchUserState {
			// The patch of a redirected id lands on its target, which takes
			// active x patch-user-state; the redirected row's own cell only
			// refuses (event-status.md, amendment 545).
			return stays(from, ev)
		}
		if !visible {
			return stepRefusal(from, ev, statusTargetNoMemberRefusal, ErrNotFound)
		}
		return nil
	case StatusAbsent, StatusRetired:
	}
	return stays(from, ev)
}

// stays takes the cell's outcome that leaves the state, or answers its
// refusal joined with ErrNotFound: every resolving cell that only refuses is a
// 404 (event-status.md, Absent and retired rows, redirected x
// patch-user-state).
func stays(from StatusState, ev StatusEvent) error {
	_, _, err := take(StatusTable, from, ev, from)
	if Refused(err) {
		return fmt.Errorf("%w: %w", ErrNotFound, err)
	}
	return err
}

// RepositoryParam reads the repository_id of GET /events/{id} as the old
// route did (legacy: optionalRepository, events.go:617-628): trimmed, empty is
// none (ok false), anything else must parse as a UUID (err ErrRepositoryInvalid).
func RepositoryParam(raw string) (repo id.ID, ok bool, err error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return id.ID{}, false, nil
	}
	r, err := id.Parse(raw)
	if err != nil {
		return id.ID{}, false, fmt.Errorf("%w: %w", ErrRepositoryInvalid, err)
	}
	return r, true, nil
}

// ReadFacts are the facts of a read (GET /events/{id} and /relations) that no
// state carries.
type ReadFacts struct {
	// Visible is the resolution's fact (see resolution).
	Visible bool
	// Repository is the repository_id as sent; "" is none (and always none
	// for /relations).
	Repository string
	// InRepository is whether the resolved Event holds a member of kind photo,
	// video or live_photo with an active occurrence in that Repository
	// (legacy: ProjectToRepository, resolver.go:52-123). It is read only when
	// Repository parses.
	InRepository bool
}

// DecideRead is the read cell of a row of status from (active x read,
// redirected x read, and the refusing rows): its refusals in the old order
// (amendment 545), the resolution's 404, a repository_id that is not a UUID
// (400), then one in which the Event holds no displayable member (404). It
// answers the parsed Repository, the zero id when none was given. A read
// writes nothing.
func DecideRead(from StatusState, f ReadFacts) (id.ID, error) {
	if err := resolution(from, StatusOnRead, f.Visible); err != nil {
		return id.ID{}, err
	}
	repo, ok, err := RepositoryParam(f.Repository)
	if err != nil {
		return id.ID{}, stepRefusal(from, StatusOnRead, statusRepositoryInvalidRefusal, err)
	}
	if ok && !f.InRepository {
		return id.ID{}, stepRefusal(from, StatusOnRead, statusRepositoryMissRefusal, ErrNotFound)
	}
	if err := stays(from, StatusOnRead); err != nil {
		return id.ID{}, err
	}
	return repo, nil
}

// DecideShare is the share cell of a row of status from (POST
// /events/{id}/share): the resolution's 404 is its only refusal (legacy:
// ResolveTx, commands.go:286; amendment 545). The share writes nothing of the
// Event; the link is share-link's.
func DecideShare(from StatusState, visible bool) error {
	if err := resolution(from, StatusOnShare, visible); err != nil {
		return err
	}
	return stays(from, StatusOnShare)
}

// Patch is the request of PATCH /events/{id} after the check the old route
// makes before the lookup (a field both set and cleared, 400,
// events.go:377-380, amendment 509). Every field as sent.
type Patch struct {
	// Title is the title override as sent, untrimmed; nil keeps the Event's.
	Title      *string
	ClearTitle bool
	// Cover is the cover override as sent; nil keeps the Event's.
	Cover      *string
	ClearCover bool
	// Hidden is the hidden flag; nil keeps the Event's.
	Hidden *bool
}

// PatchFacts are the facts of the patched row that no state carries.
type PatchFacts struct {
	// Visible is the resolution's fact (see resolution).
	Visible bool
	// Current is the row (its title, cover override and hidden flag are kept
	// where the request leaves them).
	Current Event
	// Members are the row's members, for the cover's integrity refusal.
	Members map[id.ID]bool
	// Eligible are the row's members of kind photo, video or live_photo. The
	// cover override a patch leaves is kept only when it is one of them, else
	// it is written NULL: the old route kept the resolver's cover, which is
	// selected from those members alone (events.go:398, resolver.go:160-177).
	Eligible map[id.ID]bool
}

// UserStateChange is what a patch writes: the whole user state of the row.
type UserStateChange struct {
	Title  *string // nil is NULL
	Cover  id.ID   // zero is NULL
	Hidden bool
}

// DecidePatchUserState is the patch-user-state cell of a row of status from:
// its refusals in the old order (amendment 545), the resolution's 404, a
// blank title (400), a cover that is not a UUID (400); then the integrity
// refusal of the cover the write would trip, a cover that is not a member,
// ErrConstraintConflict (legacy: commands.go:84-89 and the trigger
// event_cover_membership_update, which compares the text as sent, so a cover
// not in the canonical lower-case form is no member, nor is the nil UUID). A
// cover the request leaves is kept only when it is a member of an eligible
// kind (f.Eligible), else NULL. With no error the store writes the change.
func DecidePatchUserState(from StatusState, f PatchFacts, p Patch) (UserStateChange, error) {
	if err := resolution(from, StatusOnPatchUserState, f.Visible); err != nil {
		return UserStateChange{}, err
	}
	ch := UserStateChange{Title: f.Current.TitleOverride, Hidden: f.Current.Hidden}
	if f.Eligible[f.Current.CoverOverride] {
		ch.Cover = f.Current.CoverOverride
	}
	switch {
	case p.ClearTitle:
		ch.Title = nil
	case p.Title != nil:
		t := strings.TrimSpace(*p.Title)
		if t == "" {
			return UserStateChange{}, stepRefusal(from, StatusOnPatchUserState, statusBlankTitleRefusal, ErrBlankTitle)
		}
		ch.Title = &t
	}
	verbatim := true
	switch {
	case p.ClearCover:
		ch.Cover = id.ID{}
	case p.Cover != nil:
		c, err := id.Parse(*p.Cover)
		if err != nil {
			return UserStateChange{}, stepRefusal(from, StatusOnPatchUserState, statusCoverInvalidRefusal, fmt.Errorf("%w: %w", ErrCoverInvalid, err))
		}
		// The nil UUID is a UUID (400 passes) but never a member: the old
		// UPDATE wrote it and the trigger refused it, 409 (commands.go:84-88).
		// A cover is cleared only by ClearCover.
		ch.Cover, verbatim = c, c.String() == *p.Cover && !c.IsZero()
	}
	if p.Hidden != nil {
		ch.Hidden = *p.Hidden
	}
	if err := stays(from, StatusOnPatchUserState); err != nil {
		return UserStateChange{}, err
	}
	if !verbatim {
		return UserStateChange{}, fmt.Errorf("%w: %w", ErrConstraintConflict, ErrCoverNotMember)
	}
	if err := DecideCover(from, ch.Cover, f.Members); err != nil {
		return UserStateChange{}, fmt.Errorf("%w: %w", ErrConstraintConflict, err)
	}
	return ch, nil
}
