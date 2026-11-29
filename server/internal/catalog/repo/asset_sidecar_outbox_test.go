package repo_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"server/config"
	"server/internal/catalog"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
)

// sidecarFixture is a catalog with two Assets of one owner and three tags.
// The triggers under test fill asset_sidecar_outbox; no drain runs here.
type sidecarFixture struct {
	t        *testing.T
	database *catalog.DB
	queries  *repo.Queries
	keeper   uuid.UUID
	other    uuid.UUID
	family   int32
	sunset   int32
	derived  int32
}

func newSidecarFixture(t *testing.T) *sidecarFixture {
	t.Helper()
	directory := t.TempDir()
	if err := os.Chmod(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	database, err := catalog.Open(ctx, config.DatabaseConfig{Path: filepath.Join(directory, "catalog.sqlite3")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(context.Background()) })
	if err := database.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	f := &sidecarFixture{t: t, database: database, queries: database.Queries, keeper: uuid.New(), other: uuid.New()}
	f.exec(`INSERT INTO users (user_id, username, password, created_at, updated_at, webauthn_user_handle)
		VALUES (1, 'sidecar-owner', 'hash', 1, 1, x'01')`)
	for index, asset := range []uuid.UUID{f.keeper, f.other} {
		content := uuid.New()
		f.exec(`INSERT INTO content_objects (content_id, hash_algorithm, full_hash, file_size, created_at)
			VALUES (?, 'blake3-v1', ?, 10, 1)`, content, fullHash(index))
		f.exec(`INSERT INTO assets (asset_id, owner_id, content_id, type, original_filename, mime_type, upload_time, rating, updated_at)
			VALUES (?, 1, ?, 'PHOTO', 'photo.jpg', 'image/jpeg', 1, 0, 1)`, asset, content)
	}
	f.family = f.tag("family")
	f.sunset = f.tag("sunset")
	f.derived = f.tag("dog")
	return f
}

func fullHash(index int) string {
	hash := make([]byte, 64)
	for i := range hash {
		hash[i] = "0123456789abcdef"[index]
	}
	return string(hash)
}

func (f *sidecarFixture) exec(query string, args ...any) {
	f.t.Helper()
	if _, err := f.database.SQL.Exec(query, args...); err != nil {
		f.t.Fatal(err)
	}
}

func (f *sidecarFixture) tag(name string) int32 {
	f.t.Helper()
	tag, err := f.queries.CreateTag(context.Background(), repo.CreateTagParams{TagName: name})
	if err != nil {
		f.t.Fatal(err)
	}
	return tag.TagID
}

func (f *sidecarFixture) assign(asset uuid.UUID, tag int32, source string) {
	f.t.Helper()
	if err := f.queries.AddTagToAsset(context.Background(), repo.AddTagToAssetParams{AssetID: asset, TagID: tag, Confidence: 1, Source: source}); err != nil {
		f.t.Fatal(err)
	}
}

// revision is the Asset's queued revision, 0 when it was never queued.
func (f *sidecarFixture) revision(asset uuid.UUID) int64 {
	f.t.Helper()
	var revision int64
	err := f.database.SQL.QueryRow(`SELECT COALESCE((SELECT revision FROM asset_sidecar_outbox WHERE asset_id = ?), 0)`, asset).Scan(&revision)
	if err != nil {
		f.t.Fatal(err)
	}
	return revision
}

// settle marks every queued revision published, as a drain would, so a
// later change is visible as a new pending revision.
func (f *sidecarFixture) settle() {
	f.t.Helper()
	f.exec(`UPDATE asset_sidecar_outbox SET applied_revision = revision, retry_after = 1`)
}

func (f *sidecarFixture) pending(asset uuid.UUID) bool {
	f.t.Helper()
	var pending bool
	err := f.database.SQL.QueryRow(`SELECT COALESCE((SELECT applied_revision < revision AND retry_after IS NULL FROM asset_sidecar_outbox WHERE asset_id = ?), 0)`, asset).Scan(&pending)
	if err != nil {
		f.t.Fatal(err)
	}
	return pending
}

func ids(assets ...uuid.UUID) *string { return dbtypes.UUIDsJSONParam(assets) }

func rating(value int64) *int64 { return &value }

// Every query that writes rating, liked, or a user tag queues the Asset it
// changed, in its own statement, through the catalog triggers. The plan's
// list of write paths (portable-asset-sidecars.md, Decisions) is one subtest
// each; a path that bypassed the triggers would leave the revision at 0.
func TestAssetSidecarTriggersQueueEveryFactsWritePath(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name   string
		before func(*sidecarFixture)
		write  func(*sidecarFixture) error
		queued func(*sidecarFixture) []uuid.UUID
	}{
		{name: "UpdateAssetRating", write: func(f *sidecarFixture) error {
			return f.queries.UpdateAssetRating(ctx, repo.UpdateAssetRatingParams{AssetID: f.keeper, Rating: rating(4)})
		}},
		{name: "MutateAssetRating", write: func(f *sidecarFixture) error {
			return f.queries.MutateAssetRating(ctx, repo.UpdateAssetRatingParams{AssetID: f.keeper, Rating: rating(2)})
		}},
		{name: "UpdateAssetLike", write: func(f *sidecarFixture) error {
			return f.queries.UpdateAssetLike(ctx, repo.UpdateAssetLikeParams{AssetID: f.keeper, Liked: true})
		}},
		{name: "MutateAssetRatingAndLike", write: func(f *sidecarFixture) error {
			return f.queries.MutateAssetRatingAndLike(ctx, repo.UpdateAssetRatingAndLikeParams{AssetID: f.keeper, Rating: rating(5), Liked: true})
		}},
		{name: "BulkUpdateAssetRating", write: func(f *sidecarFixture) error {
			return f.queries.BulkUpdateAssetRating(ctx, repo.BulkUpdateAssetRatingParams{AssetIds: ids(f.keeper, f.other), Rating: rating(3)})
		}, queued: both},
		{name: "BulkUpdateAssetLiked (bulk and Agent effect)", write: func(f *sidecarFixture) error {
			return f.queries.BulkUpdateAssetLiked(ctx, repo.BulkUpdateAssetLikedParams{AssetIds: ids(f.keeper, f.other), Liked: true})
		}, queued: both},
		{name: "BulkToggleAssetLiked", write: func(f *sidecarFixture) error {
			return f.queries.BulkToggleAssetLiked(ctx, []uuid.UUID{f.keeper})
		}},
		{name: "CopyAssetUserMetadata (scan carry-over)", before: func(f *sidecarFixture) {
			f.exec(`UPDATE assets SET rating = 4, liked = 1 WHERE asset_id = ?`, f.other)
		}, write: func(f *sidecarFixture) error {
			return f.queries.CopyAssetUserMetadata(ctx, repo.CopyAssetUserMetadataParams{SourceAssetID: f.other, TargetAssetID: f.keeper})
		}},
		{name: "CopyAssetUserTags (scan carry-over)", before: func(f *sidecarFixture) {
			f.assign(f.other, f.family, "user")
		}, write: func(f *sidecarFixture) error {
			return f.queries.CopyAssetUserTags(ctx, repo.CopyAssetUserTagsParams{SourceAssetID: f.other, TargetAssetID: f.keeper})
		}},
		{name: "AddTagToAsset", write: func(f *sidecarFixture) error {
			return f.queries.AddTagToAsset(ctx, repo.AddTagToAssetParams{AssetID: f.keeper, TagID: f.family, Confidence: 1, Source: "user"})
		}},
		{name: "AddTagToAsset over a derived tag", before: func(f *sidecarFixture) {
			f.assign(f.keeper, f.derived, "ai")
		}, write: func(f *sidecarFixture) error {
			return f.queries.AddTagToAsset(ctx, repo.AddTagToAssetParams{AssetID: f.keeper, TagID: f.derived, Confidence: 1, Source: "user"})
		}},
		{name: "AddTagToAsset replacing a user tag with a derived one", before: func(f *sidecarFixture) {
			f.assign(f.keeper, f.derived, "user")
		}, write: func(f *sidecarFixture) error {
			return f.queries.AddTagToAsset(ctx, repo.AddTagToAssetParams{AssetID: f.keeper, TagID: f.derived, Confidence: 0.5, Source: "ai"})
		}},
		{name: "AddTagToAssetIfMissing", write: func(f *sidecarFixture) error {
			return f.queries.AddTagToAssetIfMissing(ctx, repo.AddTagToAssetIfMissingParams{AssetID: f.keeper, TagID: f.sunset, Confidence: 1, Source: "user"})
		}},
		{name: "RemoveTagFromAsset", before: func(f *sidecarFixture) {
			f.assign(f.keeper, f.family, "user")
		}, write: func(f *sidecarFixture) error {
			return f.queries.RemoveTagFromAsset(ctx, repo.RemoveTagFromAssetParams{AssetID: f.keeper, TagID: f.family})
		}},
		{name: "RemoveAssetTagsBySources with user", before: func(f *sidecarFixture) {
			f.assign(f.keeper, f.family, "user")
		}, write: func(f *sidecarFixture) error {
			return f.queries.RemoveAssetTagsBySources(ctx, repo.RemoveAssetTagsBySourcesParams{AssetID: f.keeper, Sources: dbtypes.StringsJSONParam([]string{"user"})})
		}},
		{name: "MergeAssetTagsForDuplicate (duplicate merge)", before: func(f *sidecarFixture) {
			f.assign(f.other, f.family, "user")
		}, write: func(f *sidecarFixture) error {
			return f.queries.MergeAssetTagsForDuplicate(ctx, repo.MergeAssetTagsForDuplicateParams{KeeperAssetID: f.keeper, DuplicateAssetID: f.other})
		}},
		{name: "MergeAssetTagsForDuplicate preferring the user's tag", before: func(f *sidecarFixture) {
			f.assign(f.keeper, f.family, "ai")
			f.assign(f.other, f.family, "user")
		}, write: func(f *sidecarFixture) error {
			return f.queries.MergeAssetTagsForDuplicate(ctx, repo.MergeAssetTagsForDuplicateParams{KeeperAssetID: f.keeper, DuplicateAssetID: f.other})
		}},
		{name: "ApplyMergedKeeperPreferences (duplicate merge)", write: func(f *sidecarFixture) error {
			return f.queries.ApplyMergedKeeperPreferences(ctx, repo.ApplyMergedKeeperPreferencesParams{KeeperAssetID: f.keeper, MergedRating: int64(4), MergedLiked: true})
		}},
		{name: "UpdateTag (rename a user tag)", before: func(f *sidecarFixture) {
			f.assign(f.keeper, f.family, "user")
			f.assign(f.other, f.family, "user")
		}, write: func(f *sidecarFixture) error {
			_, err := f.queries.UpdateTag(ctx, repo.UpdateTagParams{TagID: f.family, TagName: "relatives"})
			return err
		}, queued: both},
		{name: "DeleteTag (delete a user tag)", before: func(f *sidecarFixture) {
			f.assign(f.keeper, f.family, "user")
			f.assign(f.other, f.family, "user")
		}, write: func(f *sidecarFixture) error {
			return f.queries.DeleteTag(ctx, f.family)
		}, queued: both},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newSidecarFixture(t)
			if tc.before != nil {
				tc.before(f)
			}
			f.settle()
			queued := []uuid.UUID{f.keeper}
			if tc.queued != nil {
				queued = tc.queued(f)
			}
			before := map[uuid.UUID]int64{}
			for _, asset := range queued {
				before[asset] = f.revision(asset)
			}
			if err := tc.write(f); err != nil {
				t.Fatal(err)
			}
			for _, asset := range queued {
				if got := f.revision(asset); got <= before[asset] {
					t.Errorf("Asset %s revision = %d after the write, want above %d", asset, got, before[asset])
				}
				if !f.pending(asset) {
					t.Errorf("Asset %s is not pending and due after the write", asset)
				}
			}
		})
	}
}

func both(f *sidecarFixture) []uuid.UUID { return []uuid.UUID{f.keeper, f.other} }

// Writes that leave the user facts as they were queue nothing: derived tags,
// a rating or like set to its current value, a confidence-only refresh of a
// user tag, and a rename of a tag no one added by hand.
func TestAssetSidecarTriggersIgnoreWritesThatKeepTheFacts(t *testing.T) {
	ctx := context.Background()
	f := newSidecarFixture(t)
	f.assign(f.keeper, f.family, "user")
	f.exec(`UPDATE assets SET rating = 3 WHERE asset_id = ?`, f.keeper)
	f.settle()
	settled := f.revision(f.keeper)
	writes := []struct {
		name  string
		write func() error
	}{
		{"derived tag added", func() error {
			return f.queries.AddTagToAsset(ctx, repo.AddTagToAssetParams{AssetID: f.keeper, TagID: f.derived, Confidence: 0.9, Source: "ai"})
		}},
		{"derived tags removed", func() error {
			return f.queries.RemoveAssetTagsBySources(ctx, repo.RemoveAssetTagsBySourcesParams{AssetID: f.keeper, Sources: dbtypes.StringsJSONParam([]string{"ai", "bioclip_classify", "zeroshot"})})
		}},
		{"rating set to its value", func() error {
			return f.queries.UpdateAssetRating(ctx, repo.UpdateAssetRatingParams{AssetID: f.keeper, Rating: rating(3)})
		}},
		{"like set to its value", func() error {
			return f.queries.UpdateAssetLike(ctx, repo.UpdateAssetLikeParams{AssetID: f.keeper, Liked: false})
		}},
		{"user tag refreshed", func() error {
			return f.queries.AddTagToAsset(ctx, repo.AddTagToAssetParams{AssetID: f.keeper, TagID: f.family, Confidence: 0.5, Source: "user"})
		}},
		{"derived-only tag renamed", func() error {
			_, err := f.queries.UpdateTag(ctx, repo.UpdateTagParams{TagID: f.derived, TagName: "canine"})
			return err
		}},
		{"unrelated column updated", func() error {
			return f.queries.UpdateAssetDimensions(ctx, repo.UpdateAssetDimensionsParams{AssetID: f.keeper, Width: new(int64), Height: new(int64)})
		}},
	}
	for _, write := range writes {
		if err := write.write(); err != nil {
			t.Fatalf("%s: %v", write.name, err)
		}
		if got := f.revision(f.keeper); got != settled {
			t.Fatalf("%s queued the Asset: revision %d, want %d", write.name, got, settled)
		}
	}
}

// Purging an Asset removes its user tags through the cascade, which fires the
// tag trigger. The purge still succeeds and leaves no outbox row behind.
func TestAssetSidecarTriggersLeaveNoRowForAPurgedAsset(t *testing.T) {
	f := newSidecarFixture(t)
	f.assign(f.keeper, f.family, "user")
	f.exec(`DELETE FROM assets WHERE asset_id = ?`, f.keeper)
	if got := f.revision(f.keeper); got != 0 {
		t.Fatalf("purged Asset left an outbox row at revision %d", got)
	}
}
