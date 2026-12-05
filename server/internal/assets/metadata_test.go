package assets

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"server/config"
	"server/internal/catalog"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/foundation/testutil"
	"server/internal/media/assetmeta"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPreserveSpecificMetadataDescriptionKeepsAUserEditEvenWhenEmpty(t *testing.T) {
	existing := assetmeta.SpecificMetadata(`{"description":"","description_edited":true,"exposure":1}`)
	incoming := assetmeta.SpecificMetadata(`{"description":"embedded","camera_model":"X-T5"}`)

	merged, err := preserveSpecificMetadataDescription(existing, incoming)
	require.NoError(t, err)
	require.JSONEq(t, `{"description":"","description_edited":true,"camera_model":"X-T5"}`, string(merged))
}

func TestPreserveSpecificMetadataDescriptionFollowsAnExtractedCaption(t *testing.T) {
	existing := assetmeta.SpecificMetadata(`{"description":"old caption","camera_model":"X-T5"}`)
	incoming := assetmeta.SpecificMetadata(`{"description":"caption rewritten by another tool","camera_model":"X-T5"}`)

	merged, err := preserveSpecificMetadataDescription(existing, incoming)
	require.NoError(t, err)
	require.JSONEq(t, string(incoming), string(merged))
}

func TestPreserveSpecificMetadataDescriptionImportsWhenMissing(t *testing.T) {
	existing := assetmeta.SpecificMetadata(`{"camera_model":"X-T5"}`)
	incoming := assetmeta.SpecificMetadata(`{"description":"embedded","camera_model":"X-T5"}`)

	merged, err := preserveSpecificMetadataDescription(existing, incoming)
	require.NoError(t, err)
	require.JSONEq(t, string(incoming), string(merged))
}

func TestHasStoredExifRaw(t *testing.T) {
	require.False(t, hasStoredExifRaw(nil))
	require.False(t, hasStoredExifRaw(dbtypes.JSON(`null`)))
	require.False(t, hasStoredExifRaw(dbtypes.JSON(`{}`)))
	require.True(t, hasStoredExifRaw(dbtypes.JSON(`{"Make":"Canon"}`)))
}

func TestPrepareImportedCommonMetadataOnlyImportsRatingAndKeywordsOnce(t *testing.T) {
	rating := int32(4)
	common := assetmeta.CommonMetadata{Rating: &rating, Keywords: []string{"Travel"}}

	first, firstExtraction := prepareImportedCommonMetadata(repo.Asset{}, common)
	require.True(t, firstExtraction)
	require.Equal(t, &rating, first.Rating)
	require.Equal(t, []string{"Travel"}, first.Keywords)

	retry, firstExtraction := prepareImportedCommonMetadata(repo.Asset{
		ExifRaw: dbtypes.JSON(`{"Rating":4}`),
	}, common)
	require.False(t, firstExtraction)
	require.Nil(t, retry.Rating)
	require.Nil(t, retry.Keywords)
}

func TestPrepareImportedCommonMetadataPreservesExistingUserRating(t *testing.T) {
	embeddedRating := int32(4)
	userRating := int64(5)

	common, firstExtraction := prepareImportedCommonMetadata(repo.Asset{Rating: &userRating}, assetmeta.CommonMetadata{
		Rating: &embeddedRating,
	})

	require.True(t, firstExtraction)
	require.Nil(t, common.Rating)
}

func TestNormalizedGPSKeepsZeroCoordinates(t *testing.T) {
	lat := 0.0
	lng := 0.0

	gotLat, gotLng := normalizedGPS(&lat, &lng)

	require.NotNil(t, gotLat)
	require.NotNil(t, gotLng)
	require.Equal(t, 0.0, *gotLat)
	require.Equal(t, 0.0, *gotLng)
}

func TestNormalizedGPSRejectsInvalidCoordinates(t *testing.T) {
	lat := 91.0
	lng := 120.0

	gotLat, gotLng := normalizedGPS(&lat, &lng)

	require.Nil(t, gotLat)
	require.Nil(t, gotLng)
}

func TestGeohashesForGPSKeepsValidCoordinates(t *testing.T) {
	lat := 37.7749
	lng := -122.4194

	got5, got7 := geohashesForGPS(&lat, &lng)

	require.NotNil(t, got5)
	require.NotNil(t, got7)
	require.Equal(t, "9q8yy", *got5)
	require.Equal(t, "9q8yyk8", *got7)
}

func TestGeohashesForGPSRejectsInvalidCoordinates(t *testing.T) {
	lat := 91.0
	lng := 120.0
	normalizedLat, normalizedLng := normalizedGPS(&lat, &lng)

	got5, got7 := geohashesForGPS(normalizedLat, normalizedLng)

	require.Nil(t, got5)
	require.Nil(t, got7)
}

// Re-extraction after an in-place edit keeps a description the user wrote and
// follows a caption that only came from the file.
func TestReextractedMetadataKeepsAUserEditedDescription(t *testing.T) {
	ctx := context.Background()
	database, repositoryID := openMetadataTestCatalog(t, ctx)
	edited, extracted := uuid.New(), uuid.New()
	for _, assetID := range []uuid.UUID{edited, extracted} {
		if _, err := testutil.InsertAssetOccurrence(ctx, database.SQL, testutil.AssetOccurrenceParams{
			AssetID: assetID, RepositoryID: repositoryID, OwnerID: 1, Filename: assetID.String() + ".jpg", FileSize: 1,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := database.SQL.ExecContext(ctx, `UPDATE assets SET specific_metadata = '{"description":"first caption"}' WHERE asset_id = ?`, assetID); err != nil {
			t.Fatal(err)
		}
	}
	if err := database.Queries.MutateAssetDescription(ctx, repo.UpdateAssetDescriptionParams{AssetID: edited, Description: "written by the user"}); err != nil {
		t.Fatal(err)
	}
	for _, assetID := range []uuid.UUID{edited, extracted} {
		tx, err := database.SQL.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := ApplyAssetExtractedMetadataTx(ctx, tx, database.Queries.WithTx(tx), assetID,
			assetmeta.SpecificMetadata(`{"description":"caption rewritten by another tool"}`), assetmeta.CommonMetadata{}, nil, ""); err != nil {
			_ = tx.Rollback()
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	description := func(assetID uuid.UUID) string {
		var value string
		if err := database.SQL.QueryRowContext(ctx, `SELECT json_extract(specific_metadata, '$.description') FROM assets WHERE asset_id = ?`, assetID).Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	if got := description(edited); got != "written by the user" {
		t.Fatalf("user-edited description after re-extraction = %q", got)
	}
	if got := description(extracted); got != "caption rewritten by another tool" {
		t.Fatalf("extracted description after re-extraction = %q", got)
	}
}

// openMetadataTestCatalog opens a migrated catalog with owner 1 and one
// Repository, and returns the Repository's ID.
func openMetadataTestCatalog(t *testing.T, ctx context.Context) (*catalog.DB, uuid.UUID) {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	database, err := catalog.Open(ctx, config.DatabaseConfig{
		Path: filepath.Join(dir, "metadata.sqlite3"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(context.Background()) })
	if err := database.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	storageLocationID := uuid.New()
	repositoryID := uuid.New()
	if _, err := database.SQL.ExecContext(ctx, `
INSERT INTO users (
  user_id, username, password, created_at, updated_at, webauthn_user_handle
) VALUES (1, 'metadata-owner', 'unused', 1, 1, x'01');
INSERT INTO storage_locations (
  storage_location_id, name, path, kind, created_at, updated_at
) VALUES (?, 'root', '/media', 'default', 1, 1);
INSERT INTO repositories (
  repo_id, name, path, created_at, updated_at, default_owner_id, role, storage_location_id,
  path_case, path_normalization
) VALUES (?, 'repo', '/media/repo', 1, 1, 1, 'primary', ?, 'sensitive', 'none');`, storageLocationID, repositoryID, storageLocationID); err != nil {
		t.Fatal(err)
	}
	return database, repositoryID
}
