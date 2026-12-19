package store

import (
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/sidecar"
)

// Facts reads the facts an Asset's outbox state is derived from, as the
// store's own decisions read them, for a test that compares a decision with
// the state read back after the write.
func Facts(asset id.ID, now time.Time) db.Read[sidecar.OutboxFacts] {
	return func(q db.Query) (sidecar.OutboxFacts, error) { return loadOutbox(q, asset, now) }
}
