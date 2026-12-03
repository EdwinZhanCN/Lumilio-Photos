// Package sharing owns share links: public, token-authorized snapshots of a
// set of Assets.
//
// [Service] (built by [New]) resolves a share source (album, person, tag
// query, explicit Assets, or a pinned Agent widget) into an Asset snapshot
// at creation time, through the same owner-scoped queries the rest of the
// app uses ([server/internal/assets.Service.QueryAssets]), so a share never
// sees more than its owner could. A snapshot holds at most
// [ShareLinkMaxAssets] Assets.
//
// Only a hash of each share token is stored, keyed by a scope derived from
// the auth root secret. [Service.ResolvePublic] authorizes a raw token and
// answers [ErrShareLinkNotFound] for an expired, revoked, or unknown one
// alike; every public handler calls it first and checks
// [Service.AssetInShare] before serving an Asset.
// [ResolvedSnapshotShareService] creates a share from Assets the caller
// already resolved, such as an Event.
//
// Every operation answers a [ShareLink], the capability's own type; the
// generated share_links row is mapped inside this package and never leaves
// it.
package sharing
