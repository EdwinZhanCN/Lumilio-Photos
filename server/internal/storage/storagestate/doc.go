// Package storagestate is the vocabulary the catalog stores for Storage
// Locations and Repositories: a Repository's [RepoRole], its
// [RepositoryReachability] and [RepositoryActivity], and a Storage
// Location's [StorageLocationKind] and [StorageLocationStatus].
//
// It is a leaf: it imports no other server package, so the sqlc rows in
// [server/internal/catalog/repo] can name these types without importing the
// storage capability. The string values are persisted; renaming one is a
// catalog format change.
package storagestate
