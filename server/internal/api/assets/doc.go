// Package assets is the HTTP transport of the Asset JSON operations, the
// albums, and the library statistics, registered on Huma through
// [server/internal/api/httpx] and calling [server/internal/assets.Service],
// [server/internal/assets/albums.Service],
// [server/internal/assets/stats.Reader], and
// [server/internal/assets.Reprocessor]. Browsing and search are
// [server/internal/api/assetbrowse], media [server/internal/api/assetmedia],
// and uploads [server/internal/api/uploads].
//
// An Asset without an owner is open to anyone; otherwise the caller must be
// its owner or an administrator. Reads see an Asset in any lifecycle state,
// changes only an active one. Albums need a session and belong to their
// owner; an owned Asset joins only its owner's albums unless an
// administrator adds it. Statistics cover the whole library.
//
// Asset lifecycle commands authorize the whole selection before execution.
// The delete preview reports present files, bytes, repositories, and
// retention ([server/internal/assets.DeleteImpact]). Availability reads
// catalog facts only ([server/internal/assets.Availability]); media
// boundaries return asset/missing, asset/offline, or asset/trashed Problems
// while Missing and Trash metadata remains readable. Permanent delete,
// missing removal, empty trash, and accepting retention require confirm:
// true and audit the explicit confirmation. Repository-wide actions require
// an administrator; an ordinary empty trash is owner-scoped and preserves
// copies held elsewhere.
package assets
