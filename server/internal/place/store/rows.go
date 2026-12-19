package store

import (
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/place"
)

// ownerArg is the owner filter a statement binds from the scope (DESIGN 6.3,
// INV-07): NULL for Everyone and System, which see every owner (the old
// unscoped administrator and the pipeline), the user's id for an Of scope.
// The invalid scope sees nothing, so ok is false and the caller answers as
// for a row that does not exist.
func ownerArg(scope owner.Scope) (arg *int64, ok bool) {
	if u, one := scope.User(); one {
		v := int64(u)
		return &v, true
	}
	if scope.IsEveryone() || scope.IsSystem() {
		return nil, true
	}
	return nil, false
}

// sees reports whether the scope may touch the rows of user.
func sees(scope owner.Scope, user owner.UserID) bool { return scope.Sees(user) }

func noRows(err error) bool { return errors.Is(err, db.ErrNoRows) }

func parseID(s string) (id.ID, error) {
	v, err := id.Parse(s)
	if err != nil {
		return id.ID{}, fmt.Errorf("place store: bad identifier %q: %w", s, err)
	}
	return v, nil
}

func optTime(t db.Time) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}

// optTimeArg is a nullable instant argument: NULL for the zero instant.
func optTimeArg(t time.Time) db.Time {
	if t.IsZero() {
		return db.Time{}
	}
	return db.TimeOf(t)
}

func stale(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{place.ErrStale}, args...)...)
}

// CommitResult is what a commit of the projection or of the resolution did.
type CommitResult struct {
	Outcome place.CommitOutcome
	// Event is the event of the machine the commit raised.
	Event string
}
