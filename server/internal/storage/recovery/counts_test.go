package recovery

import (
	"testing"

	"server/internal/foundation/testutil"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// The storage view counts every non-deleted Asset with an active occurrence
// in a Repository, whatever its processing state, against the real catalog
// schema; deleted Assets and other Repositories' Assets are excluded, and a
// trashed file counts toward the Repository's Trash.
func TestCountsCountActiveRepositoryAssets(t *testing.T) {
	f := newFixture(t)
	storageLocationID, repositoryID, otherRepositoryID := uuid.New(), uuid.New(), uuid.New()
	_, err := f.database.SQL.ExecContext(f.ctx, `
INSERT INTO storage_locations (
    storage_location_id, name, path, kind, created_at, updated_at
) VALUES (?, 'root', '/media', 'default', 1, 1);
INSERT INTO repositories (
    repo_id, name, path, created_at, updated_at, default_owner_id, storage_location_id,
    path_case, path_normalization
) VALUES (?, 'counted', '/media/counted', 1, 1, ?, ?, 'sensitive', 'none'), (?, 'other', '/media/other', 1, 1, ?, ?, 'sensitive', 'none');
`, storageLocationID, repositoryID, f.owner, storageLocationID, otherRepositoryID, f.owner, storageLocationID)
	require.NoError(t, err)

	for _, seed := range []struct {
		repositoryID uuid.UUID
		status       string
		deleted      bool
	}{
		{repositoryID, `{"state":"completed"}`, false},
		{repositoryID, `{"state":"completed"}`, false},
		{repositoryID, `{"state":"processing","message":"Pending processing"}`, false},
		{repositoryID, `{"state":"failed"}`, false},
		{repositoryID, `{"state":"completed"}`, true},
		{otherRepositoryID, `{"state":"completed"}`, false},
	} {
		_, err := testutil.InsertAssetOccurrence(f.ctx, f.database.SQL, testutil.AssetOccurrenceParams{
			AssetID: uuid.New(), RepositoryID: seed.repositoryID, OwnerID: f.owner,
			MIMEType: "image/jpeg", FileSize: 1, Status: seed.status, EntryState: testutil.EntryStateTrashedIf(seed.deleted),
		})
		require.NoError(t, err)
	}

	counts, err := f.recovery.Counts(f.ctx, repositoryID)
	require.NoError(t, err)
	require.Equal(t, Counts{Assets: 4, Trash: 1, TrashBytes: 1}, counts)
}
