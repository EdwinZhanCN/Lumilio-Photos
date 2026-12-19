package store

import (
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/event"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// ErrAccessDenied is a call whose scope does not see the owner it names.
var ErrAccessDenied = errors.New("event store: the scope does not see that owner")

// checkOwner is the scope check of every function: the scope sees user, and
// user is a real user (INV-07).
func checkOwner(scope owner.Scope, user owner.UserID) error {
	if user <= 0 {
		return fmt.Errorf("%w: no owner", event.ErrInvalid)
	}
	if !scope.Sees(user) {
		return ErrAccessDenied
	}
	return nil
}

func idParam(i id.ID) string { return i.String() }

// optID is a nullable identifier column: NULL for the zero id.
func optID(i id.ID) *string {
	if i.IsZero() {
		return nil
	}
	s := i.String()
	return &s
}

func optString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// flag is an INTEGER 0/1 column.
func flag(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func parseID(s string) (id.ID, error) {
	v, err := id.Parse(s)
	if err != nil {
		return id.ID{}, fmt.Errorf("event store: bad identifier %q: %w", s, err)
	}
	return v, nil
}

func parseOptID(s *string) (id.ID, error) {
	if s == nil {
		return id.ID{}, nil
	}
	return parseID(*s)
}

func timeOf(t db.Time) time.Time {
	if !t.Valid {
		return time.Time{}
	}
	return t.Time
}

func noRows(err error) bool { return errors.Is(err, db.ErrNoRows) }

// present is a :one read used as an existence test: a miss is false.
func present(err error) (bool, error) {
	if noRows(err) {
		return false, nil
	}
	return err == nil, err
}

func micros(t time.Time) db.Time { return db.TimeOf(t) }

// eventOf maps a row of events to the model.
func eventOf(r loadEventRow) (event.Event, error) {
	var (
		e   event.Event
		err error
	)
	if e.ID, err = parseID(r.EventID); err != nil {
		return event.Event{}, err
	}
	st, ok := event.StatusOf(r.Status)
	if !ok {
		return event.Event{}, fmt.Errorf("event store: event %s has status %q", r.EventID, r.Status)
	}
	e.Status, e.Owner = st, owner.UserID(r.OwnerID)
	e.Start, e.End, e.CreatedAt, e.UpdatedAt = timeOf(r.StartAt), timeOf(r.EndAt), timeOf(r.CreatedAt), timeOf(r.UpdatedAt)
	if r.Timezone != nil {
		e.Timezone = *r.Timezone
	}
	if r.GeneratedTitle != nil {
		e.GeneratedTitle = *r.GeneratedTitle
	}
	e.TitleOverride = r.TitleOverride
	if e.GeneratedCover, err = parseOptID(r.GeneratedCoverMediaItemID); err != nil {
		return event.Event{}, err
	}
	if e.CoverOverride, err = parseOptID(r.CoverOverrideMediaItemID); err != nil {
		return event.Event{}, err
	}
	e.Hidden, e.Algorithm = r.IsHidden != 0, r.AlgorithmVersion
	return e, nil
}

// eventRow reads one event of an owner; found is false when there is none.
func eventRow(q db.Query, user owner.UserID, ev id.ID) (event.Event, bool, error) {
	r, err := loadEvent(q, loadEventParams{EventID: idParam(ev), OwnerID: int64(user)})
	if noRows(err) {
		return event.Event{}, false, nil
	}
	if err != nil {
		return event.Event{}, false, err
	}
	e, err := eventOf(r)
	return e, err == nil, err
}

// statusOf is the state of an event of an owner: Absent when there is no row.
func statusOf(q db.Query, user owner.UserID, ev id.ID) (event.StatusState, error) {
	r, err := eventStatus(q, eventStatusParams{EventID: idParam(ev), OwnerID: int64(user)})
	if noRows(err) {
		return event.StatusAbsent, nil
	}
	if err != nil {
		return "", err
	}
	st, ok := event.StatusOf(r.Status)
	if !ok {
		return "", fmt.Errorf("event store: event %s has status %q", ev, r.Status)
	}
	return st, nil
}

// membersOf lists an event's media items in order.
func membersOf(q db.Query, user owner.UserID, ev id.ID) ([]id.ID, error) {
	rows, err := memberIDs(q, memberIDsParams{EventID: idParam(ev), OwnerID: int64(user)})
	if err != nil {
		return nil, err
	}
	var out []id.ID
	for _, r := range rows {
		m, err := parseID(r.MediaItemID)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// eligibleMembersOf is the set of an event's members of kind photo, video or
// live_photo (legacy: member_assets, resolver.go:160-177).
func eligibleMembersOf(q db.Query, user owner.UserID, ev id.ID) (map[id.ID]bool, error) {
	rows, err := eligibleMemberIDs(q, eligibleMemberIDsParams{EventID: idParam(ev), OwnerID: int64(user)})
	if err != nil {
		return nil, err
	}
	out := make(map[id.ID]bool, len(rows))
	for _, r := range rows {
		m, err := parseID(r.MediaItemID)
		if err != nil {
			return nil, err
		}
		out[m] = true
	}
	return out, nil
}

// memberCount is the number of an event's members.
func memberCount(q db.Query, user owner.UserID, ev id.ID) (int, error) {
	r, err := countMembers(q, countMembersParams{EventID: idParam(ev), OwnerID: int64(user)})
	return int(r.Count), err
}

func memberSet(ids []id.ID) map[id.ID]bool {
	m := make(map[id.ID]bool, len(ids))
	for _, i := range ids {
		m[i] = true
	}
	return m
}
