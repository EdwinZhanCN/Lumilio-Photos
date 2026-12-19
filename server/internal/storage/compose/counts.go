package compose

import (
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	uploadstore "lumilio.dev/server/internal/upload/store"
)

// Counts are the catalog facts the administrator storage view shows next to a
// Repository (legacy: recovery.Counts). Assets counts every active Asset with
// a present file in it, whatever its processing state, so the column agrees
// with the removal-impact preview; the rest count its missing Assets and its
// trashed files, those held out of automatic expiry included.
type Counts struct {
	Assets, Missing, Trash, TrashBytes, TrashHeld, TrashHeldBytes int64
}

// RepositoryCounts reads the counts of one Repository on a snapshot. It touches
// no file (DESIGN 6.3 rule B: a read of tables of units built before this one).
func RepositoryCounts(repository id.ID) db.Read[Counts] {
	return func(q db.Query) (Counts, error) {
		assets, err := repositoryAssetCount(q, repositoryAssetCountParams{RepositoryID: repository.String()})
		if err != nil {
			return Counts{}, err
		}
		e, err := repositoryEntryCounts(q, repositoryEntryCountsParams{RepositoryID: repository.String()})
		if err != nil {
			return Counts{}, err
		}
		return Counts{Assets: assets.AssetCount, Missing: e.Missing, Trash: e.Trash, TrashBytes: e.TrashBytes,
			TrashHeld: e.TrashHeld, TrashHeldBytes: e.TrashHeldBytes}, nil
	}
}

// Impact is what removing a Repository registration touches in the catalog
// (legacy: PreviewRepositoryRemoval). The album count is not here: the table
// belongs to a unit built after this one (TODO(port) in ops).
//
// TODO(port): the old preview also counted the Repository's cloud import runs
// (`cloud_import_runs`); cloud-core is not a dependency of storage-svc in
// units.tsv, so the table is not read here and the count is not part of the
// impact. The ops layer reports 0. A designer's amendment adding the
// dependency lets this read join it.
type Impact struct {
	Assets, MediaBytes, ActiveTasks int64
}

// RemovalImpact reads the impact of removing a Repository on a snapshot.
func RemovalImpact(repository id.ID) db.Read[Impact] {
	return func(q db.Query) (Impact, error) {
		a, err := repositoryRemovalAssets(q, repositoryRemovalAssetsParams{RepositoryID: repository.String()})
		if err != nil {
			return Impact{}, err
		}
		scans, err := repositoryActiveScans(q, repositoryActiveScansParams{RepositoryID: repository.String()})
		if err != nil {
			return Impact{}, err
		}
		return Impact{Assets: a.Assets, MediaBytes: a.MediaBytes, ActiveTasks: scans.ActiveTasks}, nil
	}
}

// PendingStaging is the staging paths of a Repository's commits in prepared,
// committing or committed (upload/store.PendingStagingPaths, the read of that
// table's writer unit that DESIGN 8.2 step 5 names), as a read the
// operations can run without naming a transaction capability.
func PendingStaging(repository id.ID) db.Read[[]string] {
	return func(q db.Query) ([]string, error) { return uploadstore.PendingStagingPaths(q, repository) }
}
