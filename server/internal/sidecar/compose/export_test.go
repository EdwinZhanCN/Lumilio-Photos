package compose

import (
	"time"

	"lumilio.dev/server/internal/kernel/db"
)

// oldEarliestDeferredSQL is the statement Drain.Plan ran before it moved to
// queries.sql (EarliestDeferred qualifies its columns and names its result,
// which sqlc v1.30.0 needs: "retry_after is ambiguous" in the UNION ALL).
const oldEarliestDeferredSQL = `SELECT MIN(due) FROM (
				SELECT retry_after AS due FROM asset_sidecar_outbox WHERE applied_revision < revision AND retry_after > ?1
				UNION ALL
				SELECT retry_after FROM asset_sidecar_removals WHERE retry_after > ?1)`

// EarliestDeferredOldAndNew answers the old statement and the generated one
// at one instant.
func EarliestDeferredOldAndNew(now time.Time) db.Read[[2]db.Time] {
	return func(q db.Query) ([2]db.Time, error) {
		var old db.Time
		if err := q.Row(oldEarliestDeferredSQL, db.TimeOf(now)).Scan(&old); err != nil {
			return [2]db.Time{}, err
		}
		r, err := earliestDeferred(q, earliestDeferredParams{Now: db.TimeOf(now)})
		return [2]db.Time{old, r.NextDue}, err
	}
}
