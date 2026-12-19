package event

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
)

// DecideStatus is the change of an event's status by ev to want (machine
// event-status). A cell that refuses returns its *table.Refusal; the store
// maps it to the refusal the command names (ErrNotFound, ErrWouldBeEmpty,
// ErrConstraintConflict).
func DecideStatus(from StatusState, ev StatusEvent, want StatusState) (StatusState, error) {
	to, _, err := take(StatusTable, from, ev, want)
	return to, err
}

// DecideMembership is the integrity refusal of every membership write
// (insert, move or cover): the event the member is written on is active
// (INV-24; legacy trigger event_membership_active_insert/_update). An absent
// event is ErrNotFound (service.go:1013-1018); one that is redirected or
// retired is refused as an inactive target, which a caller maps to ErrNotFound
// the way the old AddAssets did (service.go:1019-1021).
func DecideMembership(target StatusState) error {
	switch target {
	case StatusActive:
		return nil
	case StatusAbsent:
		return ErrNotFound
	case StatusRedirected, StatusRetired:
		return fmt.Errorf("%w: %w", ErrNotFound, ErrInactiveTarget)
	}
	return fmt.Errorf("%w: status %q", ErrInvalid, string(target))
}

// DecideCover is the integrity refusal of a cover (generated or override)
// written on an event: only an active event has one, and it is one of the
// event's members (legacy triggers event_cover_membership_insert/_update). A
// cover on an event that is not active is refused as such; a cover that is not
// a member is ErrCoverNotMember. The zero cover is no cover and is accepted
// for every status.
func DecideCover(status StatusState, cover id.ID, members map[id.ID]bool) error {
	if cover.IsZero() {
		return nil
	}
	if status != StatusActive {
		return ErrNotEmpty
	}
	if !members[cover] {
		return ErrCoverNotMember
	}
	return nil
}

// DecideLeaveActive is the integrity refusal of an event that leaves active
// (to redirected or retired): it holds no member and no cover (legacy trigger
// event_redirect_requires_empty).
func DecideLeaveActive(members int, hasCover bool) error {
	if members > 0 || hasCover {
		return ErrNotEmpty
	}
	return nil
}

// RedirectEnd is what DecideRedirect needs to know of one end of a redirect.
type RedirectEnd struct {
	Event  id.ID
	Owner  owner.UserID
	Status StatusState
	// Redirected is whether event_redirects has a row whose old event is this
	// one (an event that was redirected before).
	Redirected bool
}

// DecideRedirect is the integrity refusal of a redirect row old -> new
// (INV-24; legacy triggers event_redirect_integrity_insert/_update): both
// events exist, have the same owner, the old one is redirected and the new
// one active, the two differ, and the new one is not itself redirected (a
// redirect is one hop, so no chain and no cycle exists).
//
// A row is never re-pointed: an event redirected to the old one keeps its
// target, and resolution follows one hop and then requires active (INV-24).
func DecideRedirect(old, to RedirectEnd) error {
	switch {
	case old.Event.IsZero() || to.Event.IsZero() || old.Event == to.Event:
		return fmt.Errorf("%w: a redirect joins two different events", ErrRedirect)
	case old.Status == StatusAbsent || to.Status == StatusAbsent:
		return fmt.Errorf("%w: %w", ErrRedirect, ErrNotFound)
	case old.Owner != to.Owner:
		return fmt.Errorf("%w: the events belong to two owners", ErrRedirect)
	case old.Status != StatusRedirected:
		return fmt.Errorf("%w: redirect source must be redirected", ErrRedirect)
	case to.Status != StatusActive:
		return fmt.Errorf("%w: redirect target must be active", ErrRedirect)
	case to.Redirected:
		return fmt.Errorf("%w: redirect chains are forbidden", ErrRedirect)
	}
	return nil
}

// Refused reports whether err is a refusal of a state table.
func Refused(err error) bool { return errors.As(err, new(*table.Refusal)) }
