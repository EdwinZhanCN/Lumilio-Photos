// Package assetbrowse is the HTTP transport of asset browsing and search,
// registered on Huma through [server/internal/api/httpx] and calling
// [server/internal/assets.Service]: the asset wall and its timeline, the
// sectioned and image search, featured photos, map points, the rating and
// liked lists, tag and folder summaries, filter options, and the asset
// types.
//
// Every operation takes an optional session; a signed-in non-administrator
// sees only their own Assets, an administrator or anonymous caller the whole
// library ([server/internal/api/assetquery.ScopeToOwner]). The wall and
// search requests keep clamping an out-of-range page instead of refusing it
// ([server/internal/api/assetquery.NormalizePagination]), so they skip
// Huma's body validation and check the rest themselves. A search similar to
// a catalog Asset sees that Asset only as its owner or an administrator
// would.
//
// The image search reads its multipart form itself ([httpx.RequestBody]),
// up to a 256 MiB image; the form spills to temporary files past 32 MiB and
// the original is never stored. Map points take an optional complete
// south, north, west, east viewport ([OptionalFloat]), antimeridian-aware,
// and each point is the whole Asset its preview shows.
package assetbrowse
