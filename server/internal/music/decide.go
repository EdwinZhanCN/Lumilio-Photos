package music

import (
	"fmt"
	"time"

	"lumilio.dev/server/internal/kernel/table"
)

// Decisions of the machines music-track-designation and music-playback-session.

// DesignationOf is the state of a track row: Absent when there is none, else
// the designation it holds.
func DesignationOf(found bool, stored Designation) DesignationState {
	if !found {
		return DesignationAbsent
	}
	return stored.State()
}

// DecideSetDesignation is events set-designation-music and
// set-designation-other (PUT .../designation and PATCH with a designation): the
// track takes the designation asked for. A track that is absent is ErrNotFound
// (the old GetTrack error, 404; questions.md E150); a designation that is
// neither is ErrInvalid. stale is whether the request's revision is not the
// row's own: a present track then takes the cell's refusal, ErrConflict, and
// nothing is written (the revision fence [G1], amendment 496).
func DecideSetDesignation(from DesignationState, want Designation, stale bool) (DesignationState, error) {
	if !want.Valid() {
		return from, fmt.Errorf("%w: designation must be music or other", ErrInvalid)
	}
	ev := DesOnSetMusic
	if want == Other {
		ev = DesOnSetOther
	}
	if stale && from != DesignationAbsent {
		// The revision fence [G1]: the cell's refusal, nothing written
		// (music.sql:138-160, service.go:997-999; amendment 496).
		_, refusal := DesignationTable.Step(from, ev)
		if refusal == nil {
			return from, fmt.Errorf("%w: %s x %s has no refusal", ErrTarget, from, ev)
		}
		return from, fmt.Errorf("%w: %w", ErrConflict, refusal)
	}
	to, err := take(DesignationTable, from, ev, want.State())
	return to, notFound(from, err)
}

// DecideSync is event sync: a metadata sync keeps the stored designation, or
// takes the one an override holds (service.go:784-786, 518-521). want is what
// the merge of the stored value and the overrides chose. A track that is absent
// is left absent (the follower music_asset_insert makes the row of every audio
// Asset, so a sync never meets an absent audio track).
func DecideSync(from DesignationState, want Designation) (DesignationState, error) {
	if from == DesignationAbsent {
		return from, nil
	}
	return take(DesignationTable, from, DesOnSync, want.State())
}

// DecideReset is event reset-overrides: the overrides are deleted and the
// designation returns to music (questions.md E152). A track that is absent is
// ErrNotFound.
func DecideReset(from DesignationState) (DesignationState, error) {
	to, err := take(DesignationTable, from, DesOnResetOverrides, DesignationMusic)
	return to, notFound(from, err)
}

func notFound(from DesignationState, err error) error {
	if err != nil && from == DesignationAbsent {
		return fmt.Errorf("%w: %w", ErrNotFound, err)
	}
	return err
}

// SessionOf is the state of a playback session at now: (none) when no row of
// the owner has the id (amendment 537), else the status the row holds, and
// lapsed for an active one whose expiry is not in the future (derived at read
// time only, never written back; questions.md E146).
func SessionOf(found bool, status string, expires, now time.Time) SessionState {
	if !found {
		return SessionNone
	}
	switch status {
	case "active":
		if expires.After(now) {
			return SessionActive
		}
		return SessionLapsed
	case "expired":
		return SessionExpired
	case "deleted":
		return SessionDeleted
	}
	return SessionState(status)
}

// DecideCreate is event CreateAnother for the POST's own session: the one
// state the (none) row's cell inserts (amendment 537). Another session is not
// stepped: its cell leaves it as it is. A cell that refuses answers its
// refusal; a cell that inserts no single state is ErrTarget.
func DecideCreate() (SessionState, error) {
	outs, refusal := SessionTable.Step(SessionNone, SessionOnCreateAnother)
	var to []SessionState
	for _, o := range outs {
		if o.Kind == table.To && o.State != SessionNone {
			to = append(to, o.State)
		}
	}
	if len(to) != 1 {
		if refusal != nil {
			return SessionNone, refusal
		}
		return SessionNone, fmt.Errorf("%w: %s x %s inserts no single state: %v", ErrTarget, SessionNone, SessionOnCreateAnother, outs)
	}
	return to[0], nil
}

// StoredStatus is the status column a session in state s is written with:
// lapsed is derived at read time and (none) is no row, so neither is stored.
func StoredStatus(s SessionState) (string, error) {
	switch s {
	case SessionActive, SessionExpired, SessionDeleted:
		return string(s), nil
	case SessionNone, SessionLapsed:
	}
	return "", fmt.Errorf("%w: %s is not a stored status", ErrTarget, s)
}

// DecideList is event ListEntries: only an active session lists its entries.
// An id that names no session of the owner is the (none) row's refusal,
// ErrNotFound (amendment 537); every other refusal is ErrPlaybackExpired.
func DecideList(from SessionState) error {
	if _, err := take(SessionTable, from, SessionOnListEntries, from); err != nil {
		if from == SessionNone {
			return fmt.Errorf("%w: %w", ErrNotFound, err)
		}
		return fmt.Errorf("%w: %w", ErrPlaybackExpired, err)
	}
	return nil
}

// DecideExpire is event ExpireRequest: a session takes the one state its
// cell names (expired in every present row), the DELETE being idempotent (the
// update has no status predicate, so a present row is written whatever its
// target, music.sql:547-550). An id that names no session of the owner is the
// (none) row's refusal, ErrNotFound (amendment 537); a cell of that row that
// takes the event has no row to write. write says whether the store writes
// (DESIGN 5.3, amendment 442); a cell that names no single target is ErrTarget.
func DecideExpire(from SessionState) (to SessionState, write bool, err error) {
	outs, refusal := SessionTable.Step(from, SessionOnExpireRequest)
	var targets []SessionState
	for _, o := range outs {
		if o.Kind == table.To {
			targets = append(targets, o.State)
		}
	}
	if len(targets) != 1 {
		if refusal != nil {
			if from == SessionNone {
				return from, false, fmt.Errorf("%w: %w", ErrNotFound, refusal)
			}
			return from, false, refusal
		}
		return from, false, fmt.Errorf("%w: %s x %s names no single state: %v", ErrTarget, from, SessionOnExpireRequest, outs)
	}
	return targets[0], from != SessionNone, nil
}

// ExpiryOf is the instant a session created at now expires.
func ExpiryOf(now time.Time) time.Time { return now.Add(PlaybackSessionTTL) }

// CheckPlaybackSize refuses a source of more entries than a session holds.
func CheckPlaybackSize(total int64) error {
	if total > MaxPlaybackEntries {
		return ErrPlaybackTooLarge
	}
	return nil
}
