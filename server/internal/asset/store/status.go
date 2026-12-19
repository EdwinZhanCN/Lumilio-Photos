package store

import (
	"fmt"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
)

// SetStatus writes the processing status of an Asset. The pipeline model
// decides the status from the stage states (pipeline.DecideStatus); this is
// the one statement that stores it, and its one caller is pipeline/store: every
// stage request and every acknowledgement writes it (legacy:
// work/pipeline/catalog.go:97, ingest/commit/catalog_handlers.go:765-777;
// followers.tsv, amendment 305).
func SetStatus(tx db.Tx, aid id.ID, s asset.Status) error {
	if !s.Valid() {
		return fmt.Errorf("%w: status %q", ErrInvalid, s)
	}
	// sqlc:unsupported confine SetStatus
	res, err := tx.Exec("UPDATE assets SET status = ?2, updated_at = ?3 WHERE asset_id = ?1", aid.String(), s.Doc(), db.TimeOf(tx.Now()))
	return touched(res, err, "set status")
}
