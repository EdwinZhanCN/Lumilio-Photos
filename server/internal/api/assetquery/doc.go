// Package assetquery builds asset-wall browse queries and their responses,
// for the gin handlers and the Huma operations alike: it imports neither.
//
// [Build] turns a browse request (filter, sort, stack mode, viewer timezone,
// page) into [server/internal/assets.QueryAssetsParams], reading date-only
// bounds in the viewer's timezone. [NormalizePagination],
// [ValidateSearchType], [ValidateSortBy], [ValidateStackMode], and
// [ScopeToOwner] are the request checks and owner scope every browse
// operation shares, and [BrowseResponse] is the page the asset wall renders.
// The asset list, the timeline, the Agent pins, and the person asset list
// use them. A search shares [ValidateEnhancementMode],
// [RejectSearchStackMode], and its page, [SearchResponse].
package assetquery
