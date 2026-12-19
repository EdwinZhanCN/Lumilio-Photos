package compose

import (
	"fmt"

	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/scan"
	scanstore "lumilio.dev/server/internal/scan/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// LifecycleScanBy is the requester of the scan a relocated or registered
// Repository gets (legacy: the initial scan enqueuer, "storage_lifecycle").
const LifecycleScanBy = "storage_lifecycle"

// CutOverRepository moves a Repository in maintenance to its new path and
// writes the `update_repository_location` audit row in the same transaction
// (legacy: storage/repo_reconnect.go:387-397): an audit that cannot be written
// fails the cutover, and nothing moves.
//
// The scan index is re-anchored in the same transaction, after the audit row,
// by Reanchor (legacy: repo_reconnect.go:384; amendment 477).
func CutOverRepository(rid id.ID, c storagestore.Cutover, audit storage.AuditInput) db.Write[storagestore.Repo] {
	return func(tx db.Tx) (storagestore.Repo, error) {
		r, err := (storagestore.Repositories{}).CutOver(rid, c)(tx)
		if err != nil {
			return storagestore.Repo{}, err
		}
		if _, err := storagestore.RecordAudit(tx, audit); err != nil {
			return storagestore.Repo{}, fmt.Errorf("audit repository reconnect: %w", err)
		}
		if _, err := Reanchor(rid)(tx); err != nil {
			return storagestore.Repo{}, err
		}
		return r, nil
	}
}

// Reanchor re-anchors a relocated Repository inside the caller's transaction
// (legacy: repo_relocate_observation.go:25-65, called at repo_reconnect.go:384;
// amendment 477, DESIGN 11). In this order:
//
//  1. every entry forgets its change time and file id (repository-entry D3): a
//     relocated tree usually sits on another volume, so the next scan records
//     them afresh from an equal size and mtime instead of rehashing;
//  2. the running scan ends cancelled with the flag and finished_at set
//     (legacy :40-46), the `relocate` event of repository-scan;
//  3. one full manual scan by the lifecycle is queued, or the queued one is
//     widened to the whole Repository, due now, trigger and requester kept
//     (legacy :47-63).
func Reanchor(rid id.ID) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		if _, err := (assetstore.Entries{}).ForgetFileIdentity(tx, rid); err != nil {
			return struct{}{}, fmt.Errorf("forget relocated file identities: %w", err)
		}
		if _, err := (scanstore.Scans{}).Relocate(rid)(tx); err != nil {
			return struct{}{}, fmt.Errorf("end running repository scan: %w", err)
		}
		if _, err := (scanstore.Scans{}).Request(rid, scan.Request{Trigger: scan.TriggerManual, RequestedBy: LifecycleScanBy})(tx); err != nil {
			return struct{}{}, fmt.Errorf("queue relocated repository scan: %w", err)
		}
		return struct{}{}, nil
	}
}
