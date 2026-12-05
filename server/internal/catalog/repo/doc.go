// Package repo is the sqlc-generated query layer over the catalog baseline
// (server/migrations/000001_storage_baseline.up.sql), plus a few hand-written
// helpers for query plans and model extensions.
//
// [Queries] is the only typed access to catalog tables; [Querier] is its
// interface. Generated files are produced by `task server:sqlc` from
// internal/catalog/repo/queries and must not be edited by hand. Columns are
// mapped by sqlc overrides to the column codecs in
// [server/internal/catalog/dbtypes] and, for types another owner defines, to
// leaf packages (for example
// [server/internal/storage/repocfg.RepositoryConfig] and
// [server/internal/media/assetmeta.SpecificMetadata]). The Atlas rule
// catalog-repo-leaves keeps every import a leaf, so no capability is ever
// below this package.
package repo
