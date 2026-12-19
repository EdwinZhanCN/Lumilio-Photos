package store

import (
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/receipt"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	"lumilio.dev/server/internal/upload"
)

// listedSQL is the one fact OperationStatus reads: the Asset is listed. An
// Asset that is gone, not active or in no media item has nothing to wait for
// and reads listed (legacy: GetOwnedIngestReceipt, operation_receipts.sql:
// 16-35). The listable predicate is assetstore.Listable on the media item's
// primary Asset, the fragment every list uses (I-7, amendment 174).
var listedSQL = `SELECT NOT EXISTS (
	SELECT 1
	FROM assets asset
	JOIN media_item_assets member ON member.asset_id = asset.asset_id
	JOIN media_items item ON item.media_item_id = member.media_item_id
	WHERE asset.asset_id = ?1
	  AND asset.lifecycle_state = 'active'
	  AND NOT ` + assetstore.Listable("item.primary_asset_id") + `
)`

// OperationStatuses reads the ingest receipts of ids that the scope sees, in
// the order of ids; a receipt that is unknown, of another kind or another
// owner's is left out (legacy: Service.OperationStatuses). The status of each
// is upload.OperationStatus of its receipt state and the listed fact, read in
// one snapshot.
//
// The receipt is read through its staging commit, as the old owner's join
// reads it (legacy: GetOwnedIngestReceipt, operation_receipts.sql:36-40): a
// receipt whose commit is gone (deleted with its Repository) or not the
// scope's joins nothing and reads as receipt.None, so its status is derived
// again as upload.StatusNone and the upload is left out
// (upload-operation-status E9, amendment 501; service.go:403-407).
func OperationStatuses(scope owner.Scope, ids []id.ID) db.Read[[]upload.Operation] {
	return func(q db.Query) ([]upload.Operation, error) {
		out := make([]upload.Operation, 0, len(ids))
		for _, rid := range ids {
			r, found, err := receiptstore.Get(q, rid)
			if err != nil {
				return nil, err
			}
			if !found || r.Kind != receipt.KindIngest {
				continue
			}
			state, listed := receipt.None, true
			var c upload.StagingCommit
			if cid, perr := id.Parse(r.Subject); perr == nil { // a subject that is no commit id names no upload
				if c, found, err = loadScoped(q, scope, cid); err != nil {
					return nil, err
				}
				if found {
					state = r.State
				}
			}
			if state != receipt.None && !c.Asset.IsZero() {
				if err := q.Row(listedSQL, c.Asset.String()).Scan(&listed); err != nil {
					return nil, err
				}
			}
			status := upload.OperationStatus(state, listed)
			if status == upload.StatusNone {
				continue
			}
			out = append(out, upload.Operation{ReceiptID: rid.String(), Filename: c.OriginalFilename, Status: status})
		}
		return out, nil
	}
}
