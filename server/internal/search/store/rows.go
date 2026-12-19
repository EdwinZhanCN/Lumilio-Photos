package store

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/search"
)

// ownerArg is the owner filter a statement binds from the scope (DESIGN 6.3,
// INV-07): NULL for Everyone and System, which see every owner (the old
// unscoped administrator and the pipeline), the user's id for an Of scope. The
// invalid scope sees nothing, so ok is false and the caller answers as for a
// row that does not exist.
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

func noRows(err error) bool { return errors.Is(err, db.ErrNoRows) }

func parseID(s string) (id.ID, error) {
	v, err := id.Parse(s)
	if err != nil {
		return id.ID{}, fmt.Errorf("search store: bad identifier %q: %w", s, err)
	}
	return v, nil
}

func stale(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{search.ErrStale}, args...)...)
}

// CommitResult is what a commit of a prepared page or batch did.
type CommitResult struct {
	Outcome search.CommitOutcome
	// Event is the event of the machine the commit raised.
	Event string
}

// refusedCell reports a refusal of a cell of a state table: the old statement
// matched no row, which the caller treats as nothing to do.
func refusedCell(err error) bool {
	var r *table.Refusal
	return errors.As(err, &r)
}
