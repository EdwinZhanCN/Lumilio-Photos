package store

import (
	"fmt"

	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/sidecar"
)

// RestoreFacts applies a proven sidecar record to an Asset an entry was just
// bound to, inside that bind's transaction; it reads nothing from disk. It is
// the one home of the old restoreFactsTx (legacy:
// server/internal/storage/scan/sidecar.go:74-150), called by the scan's
// commits and by a trash adoption (amendment 446). The catalog wins: the
// record's facts are taken only while the catalog holds none of its own, or
// still holds those an earlier restore left and the record is newer.
func RestoreFacts(tx db.Tx, asset id.ID, rec sidecar.Record) (sidecar.Restore, error) {
	gate, err := Outbox{}.RestoreGate(asset)(tx)
	if err != nil {
		return sidecar.RestoreNone, err
	}
	if !gate.Found {
		return sidecar.RestoreNone, fmt.Errorf("read the facts of asset %s: no such Asset", asset)
	}
	updatedAt := rec.UpdatedAt.UTC().UnixMicro()
	replace := false
	switch {
	case !gate.Queued && !gate.HasFacts:
		if rec.Empty() {
			return sidecar.RestoreNone, nil
		}
	case !gate.Queued:
		// Facts no trigger saw: nothing to queue, and the catalog's stand.
		return sidecar.RestoreCatalogWins, nil
	case gate.Restored != 0 && gate.Restored == gate.Revision && updatedAt > gate.UpdatedAt.UTC().UnixMicro():
		replace = true
	default:
		if updatedAt != gate.UpdatedAt.UTC().UnixMicro() {
			if _, err := (Outbox{}).Requeue(tx, asset); err != nil {
				return sidecar.RestoreNone, fmt.Errorf("queue the sidecars of asset %s: %w", asset, err)
			}
		}
		return sidecar.RestoreCatalogWins, nil
	}

	var rating *int64
	if rec.Rating != nil {
		v := int64(*rec.Rating)
		rating = &v
	}
	if err := (assetstore.Assets{}).SetRatingAndLiked(tx, asset, rating, rec.Liked); err != nil {
		return sidecar.RestoreNone, fmt.Errorf("restore rating and liked of asset %s: %w", asset, err)
	}
	tags := assetstore.Tags{}
	if replace {
		if err := tags.RemoveBySources(tx, asset, []string{"user"}); err != nil {
			return sidecar.RestoreNone, fmt.Errorf("replace user tags of asset %s: %w", asset, err)
		}
	}
	for _, name := range rec.Tags {
		tag, err := assetstore.GetOrCreateTagExact(tx, name)
		if err != nil {
			return sidecar.RestoreNone, fmt.Errorf("resolve tag %q: %w", name, err)
		}
		if err := tags.Add(tx, asset, tag.ID, 1, "user"); err != nil {
			return sidecar.RestoreNone, fmt.Errorf("restore tag %q on asset %s: %w", name, asset, err)
		}
	}
	if _, err := (Outbox{}).MarkRestored(tx, asset, rec.UpdatedAt); err != nil {
		return sidecar.RestoreNone, fmt.Errorf("carry the sidecar time of asset %s: %w", asset, err)
	}
	return sidecar.RestoreApplied, nil
}
