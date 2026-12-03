//go:build sqlite_fts5

package assets

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"server/config"
	"server/internal/catalog"
	"server/internal/foundation/testutil"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestAssetDetailOCRPreservesProviderInsertionOrder(t *testing.T) {
	catalog, assetID := openAssetDetailOCRTestCatalog(t)
	ctx := context.Background()

	_, err := catalog.SQL.ExecContext(ctx, `
INSERT INTO ocr_results (
    asset_id, model_id, total_count, processing_time_ms, created_at, updated_at
) VALUES (?, 'fixture', 3, 9, 1, 1);
INSERT INTO ocr_text_items (
    asset_id, text_content, confidence, bounding_box, text_length, area_pixels, created_at
) VALUES
    (?, 'first provider line', 0.51, '[[0,0],[1,0],[1,1],[0,1]]', 19, 1, 1),
    (?, 'second provider line', 0.99, '[[0,2],[1,2],[1,3],[0,3]]', 20, 1, 2),
    (?, 'third provider line', 0.75, '[[0,4],[1,4],[1,5],[0,5]]', 19, 1, 3);
`, assetID, assetID, assetID, assetID)
	require.NoError(t, err)

	row, err := catalog.Queries.GetAssetWithRelations(ctx, assetID)
	require.NoError(t, err)
	detail := assetDetailFromRow(row)
	require.NotNil(t, detail.OCR)
	require.Equal(t, time.UnixMicro(1).UTC(), *detail.OCR.CreatedAt)
	require.Equal(t, time.UnixMicro(1).UTC(), *detail.OCR.UpdatedAt)
	require.Equal(t, []string{
		"first provider line",
		"second provider line",
		"third provider line",
	}, ocrTextContents(detail.OCR.TextItems))
}

func TestAssetDetailOCRDistinguishesMissingAndZeroItemResults(t *testing.T) {
	catalog, assetID := openAssetDetailOCRTestCatalog(t)
	ctx := context.Background()

	row, err := catalog.Queries.GetAssetWithRelations(ctx, assetID)
	require.NoError(t, err)
	detail := assetDetailFromRow(row)
	require.Nil(t, detail.OCR)

	_, err = catalog.SQL.ExecContext(ctx, `
INSERT INTO ocr_results (
    asset_id, model_id, total_count, processing_time_ms, created_at, updated_at
) VALUES (?, 'fixture', 0, 3, 1, 1)
`, assetID)
	require.NoError(t, err)

	row, err = catalog.Queries.GetAssetWithRelations(ctx, assetID)
	require.NoError(t, err)
	detail = assetDetailFromRow(row)
	require.NotNil(t, detail.OCR)
	require.Empty(t, detail.OCR.TextItems)
}

func ocrTextContents(items []AssetOCRTextItem) []string {
	contents := make([]string, len(items))
	for i, item := range items {
		contents[i] = item.TextContent
	}
	return contents
}

func openAssetDetailOCRTestCatalog(t *testing.T) (*catalog.DB, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0o700))
	catalog, err := catalog.Open(ctx, config.DatabaseConfig{
		Path: filepath.Join(dir, "library.sqlite3"),
	})
	require.NoError(t, err)
	require.NoError(t, catalog.Migrate(ctx))
	t.Cleanup(func() { require.NoError(t, catalog.Close(context.Background())) })

	storageLocationID := uuid.New()
	repositoryID := uuid.New()
	assetID := uuid.New()
	_, err = catalog.SQL.ExecContext(ctx, `
INSERT INTO users (
    user_id, username, password, created_at, updated_at, webauthn_user_handle
) VALUES (1, 'ocr-owner', 'hash', 1, 1, x'01');
INSERT INTO storage_locations (
    storage_location_id, name, path, kind, created_at, updated_at
) VALUES (?, 'root', '/media', 'default', 1, 1);
INSERT INTO repositories (
    repo_id, name, path, created_at, updated_at, default_owner_id, storage_location_id,
    path_case, path_normalization
) VALUES (?, 'repo', '/media/repo', 1, 1, 1, ?, 'sensitive', 'none');
`, storageLocationID, repositoryID, storageLocationID)
	require.NoError(t, err)
	_, err = testutil.InsertAssetOccurrence(ctx, catalog.SQL, testutil.AssetOccurrenceParams{
		AssetID: assetID, RepositoryID: repositoryID, OwnerID: 1,
		AssetType: "PHOTO", Filename: "ocr.jpg", MIMEType: "image/jpeg", FileSize: 1,
	})
	require.NoError(t, err)
	return catalog, assetID
}

func TestAssetDetailFacesDecodeCatalogTimestampsAndFlags(t *testing.T) {
	catalog, assetID := openAssetDetailOCRTestCatalog(t)
	ctx := context.Background()

	_, err := catalog.SQL.ExecContext(ctx, `
INSERT INTO face_results (
    asset_id, model_id, total_faces, processing_time_ms, created_at, updated_at
) VALUES (?, 'fixture-face', 2, 12, 1, 2);
INSERT INTO face_items (
    id, asset_id, face_id, bounding_box, confidence, is_primary, created_at
) VALUES
    (11, ?, 'face-a', '[1,2,3,4]', 0.62, 0, 1),
    (12, ?, 'face-b', '[5,6,7,8]', 0.97, 1, 1);
`, assetID, assetID, assetID)
	require.NoError(t, err)

	row, err := catalog.Queries.GetAssetWithRelations(ctx, assetID)
	require.NoError(t, err)
	detail := assetDetailFromRow(row)
	require.NotNil(t, detail.Faces, "a populated relation must not be dropped by decoding")
	require.Equal(t, "fixture-face", detail.Faces.ModelID)
	require.Equal(t, time.UnixMicro(1).UTC(), *detail.Faces.CreatedAt)
	require.Equal(t, time.UnixMicro(2).UTC(), *detail.Faces.UpdatedAt)
	require.Len(t, detail.Faces.Faces, 2)
	// Primary first, then by confidence, as the relation query orders them.
	require.Equal(t, int64(12), detail.Faces.Faces[0].ID)
	require.True(t, *detail.Faces.Faces[0].IsPrimary)
	require.False(t, *detail.Faces.Faces[1].IsPrimary)
	require.JSONEq(t, `[5,6,7,8]`, string(detail.Faces.Faces[0].BoundingBox))
}

func TestAssetDetailThumbnailsDecode(t *testing.T) {
	catalog, assetID := openAssetDetailOCRTestCatalog(t)
	ctx := context.Background()

	_, err := catalog.SQL.ExecContext(ctx, `
INSERT INTO thumbnails (asset_id, size, artifact_fence, artifact_version, artifact_name, mime_type, created_at)
VALUES (?, 'medium', 'fence', 'v1', 'medium.webp', 'image/webp', 1),
       (?, 'small', 'fence', 'v1', 'small.webp', 'image/webp', 1);
`, assetID, assetID)
	require.NoError(t, err)

	row, err := catalog.Queries.GetAssetWithRelations(ctx, assetID)
	require.NoError(t, err)
	detail := assetDetailFromRow(row)
	require.Len(t, detail.Thumbnails, 2, "a populated relation must not be dropped by decoding")
	require.Equal(t, "small", detail.Thumbnails[0].Size)
	require.Equal(t, "medium", detail.Thumbnails[1].Size)
	require.Equal(t, "image/webp", detail.Thumbnails[0].MimeType)
	require.NotZero(t, detail.Thumbnails[0].ThumbnailID)
}
