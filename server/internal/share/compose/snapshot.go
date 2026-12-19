package compose

import (
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/share"
	sharestore "lumilio.dev/server/internal/share/store"
)

// CreateResolved writes, in the caller's transaction, the asset_snapshot link of
// the ids the caller resolved in it (legacy: CreateResolvedSnapshotTx,
// sharing/service.go:115-138; the Event share, api/events/events.go:425-457;
// amendment 478). nl is as ops.Service.Mint made it; its source is set here to an
// asset snapshot of ref over ids. Links.Create answers the raw share.ErrTooLarge
// or share.ErrSourceEmpty before any statement, so the caller picks the status.
func CreateResolved(user owner.UserID, nl sharestore.NewLink, ids []id.ID, ref string) db.Write[share.Link] {
	nl.SourceKind, nl.SourceRef, nl.AssetIDs = share.SourceAssetSnapshot, &ref, ids
	return sharestore.Links{}.Create(owner.Of(user), nl)
}
