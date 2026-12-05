package upload

import (
	"context"
	"strings"
	"testing"
	"time"

	"server/internal/catalog"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/foundation/testutil"
	"server/internal/storage"

	"github.com/google/uuid"
)

// ingestedUpload is one upload in the catalog state its ingest leaves behind:
// the Asset is active in its own media item, the first analyze is requested
// but not yet run, and the ingest receipt is completed.
type ingestedUpload struct {
	filename  string
	assetID   uuid.UUID
	contentID uuid.UUID
	receiptID uuid.UUID
}

type operationStatusFixture struct {
	t          *testing.T
	ctx        context.Context
	catalog    *catalog.DB
	repository storage.Repository
	ownerID    int32
	service    *Service
}

func newOperationStatusFixture(t *testing.T) *operationStatusFixture {
	t.Helper()
	ctx := context.Background()
	database, repository, _, _ := newPersistentSessionFixture(t)
	user, err := database.Queries.CreateUser(ctx, repo.CreateUserParams{
		Username: "uploader", Password: "not-used", DisplayName: "Uploader", Role: "admin",
		WebauthnUserHandle: []byte("uploader-handle"),
	})
	if err != nil {
		t.Fatal(err)
	}
	return &operationStatusFixture{
		t: t, ctx: ctx, catalog: database, repository: repository, ownerID: user.UserID,
		service: NewService(database.Queries, database.Queries, nil, nil, nil, nil),
	}
}

func (f *operationStatusFixture) exec(query string, args ...any) {
	f.t.Helper()
	if _, err := f.catalog.SQL.ExecContext(f.ctx, query, args...); err != nil {
		f.t.Fatalf("exec %q: %v", query, err)
	}
}

// ingest writes what an ingest job commits before it completes the receipt:
// the activated Asset with its media item and pending pipeline stages
// (assets.ApplyAssetActivationTx), the completed staging commit, and the
// completed ingest receipt.
func (f *operationStatusFixture) ingest(filename string) ingestedUpload {
	f.t.Helper()
	upload := ingestedUpload{filename: filename, assetID: uuid.New(), receiptID: uuid.New()}
	occurrence, err := testutil.InsertAssetOccurrence(f.ctx, f.catalog.SQL, testutil.AssetOccurrenceParams{
		AssetID: upload.assetID, RepositoryID: f.repository.RepoID, OwnerID: f.ownerID,
		Filename: filename, MIMEType: "image/jpeg", FileSize: 1, Status: `{"state":"processing"}`,
	})
	if err != nil {
		f.t.Fatal(err)
	}
	upload.contentID = occurrence.ContentID
	mediaItemID, now := uuid.New(), dbtypes.NewTimestamp(time.Now().UTC())
	if err := f.catalog.Queries.CreateMediaItemForAsset(f.ctx, repo.CreateMediaItemForAssetParams{
		MediaItemID: mediaItemID, OwnerID: &f.ownerID,
		RepositoryID: uuid.NullUUID{UUID: f.repository.RepoID, Valid: true}, MediaKind: "photo",
		AssetID: uuid.NullUUID{UUID: upload.assetID, Valid: true}, CreatedAt: now,
	}); err != nil {
		f.t.Fatal(err)
	}
	if err := f.catalog.Queries.AttachAssetToMediaItem(f.ctx, repo.AttachAssetToMediaItemParams{
		AssetID: upload.assetID, MediaItemID: mediaItemID, Relation: "original", CreatedAt: now,
	}); err != nil {
		f.t.Fatal(err)
	}
	for _, stage := range []string{"analyze", "derivatives", "enrich"} {
		f.exec(`INSERT INTO asset_pipeline_state (asset_id, source_content_id, stage, pipeline_version, desired_version, applied_version, priority, updated_at)
			VALUES (?, ?, ?, 'fixture', 1, 0, 2, 1)`, upload.assetID, upload.contentID, stage)
	}
	commitID := uuid.New()
	f.exec(`INSERT INTO repository_staging_commits (commit_id, repository_id, owner_id, source_kind, staging_path, target_path, original_filename, mime_type, full_hash, file_size, status, entry_id, asset_id, created_at, updated_at, completed_at)
		VALUES (?, ?, ?, 'upload', 'staging/upload', ?, ?, 'image/jpeg', ?, 1, 'completed', ?, ?, 1, 1, 1)`,
		commitID, f.repository.RepoID, f.ownerID, filename, filename, strings.Repeat("a", 64), occurrence.EntryID, upload.assetID)
	f.exec(`INSERT INTO catalog_operation_receipts (receipt_id, kind, subject_id, desired_version, applied_version, state, created_at, updated_at)
		VALUES (?, 'ingest', ?, 1, 1, 'completed', 1, 1)`, upload.receiptID, commitID)
	return upload
}

func (f *operationStatusFixture) status(upload ingestedUpload) OperationStatus {
	f.t.Helper()
	statuses, err := f.service.OperationStatuses(f.ctx, []uuid.UUID{upload.receiptID}, f.ownerID)
	if err != nil {
		f.t.Fatal(err)
	}
	if len(statuses) != 1 {
		f.t.Fatalf("statuses of %s = %+v", upload.filename, statuses)
	}
	return statuses[0]
}

// browsed counts the media items the library browse (the unified expanded
// list behind POST /api/v1/assets/list) finds for upload's filename.
func (f *operationStatusFixture) browsed(upload ingestedUpload) int64 {
	f.t.Helper()
	count, err := f.catalog.Queries.CountMediaItemsUnified(f.ctx, repo.CountMediaItemsUnifiedParams{
		Query: upload.filename, RepositoryID: f.repository.RepoID.String(),
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return count
}

// requireReported checks the status upload reads as next to the number of
// browse rows the library finds for it.
func (f *operationStatusFixture) requireReported(upload ingestedUpload, wantStatus string, wantBrowsed int64) {
	f.t.Helper()
	status, browsed := f.status(upload), f.browsed(upload)
	if status.Status != wantStatus || browsed != wantBrowsed {
		f.t.Fatalf("%s: status %q with %d browse rows, want %q with %d", upload.filename, status.Status, browsed, wantStatus, wantBrowsed)
	}
	if status.Terminal() != (wantStatus != "pending") {
		f.t.Fatalf("%s: status %q reads terminal=%t", upload.filename, status.Status, status.Terminal())
	}
}

// An upload whose ingest receipt completed is reported completed only once
// browse lists it. Ingest completes the receipt as soon as it has made the
// Asset, but the wall lists a media item only after its primary asset's
// first analyze, a separate job; the client that waited for "completed" and
// then listed the library did not find its file (the flaky People merge E2E).
func TestOperationStatusIsCompletedOnlyOnceBrowseListsTheUpload(t *testing.T) {
	f := newOperationStatusFixture(t)

	analyzed := f.ingest("analyzed.jpg")
	f.requireReported(analyzed, "pending", 0)
	f.exec(`UPDATE asset_pipeline_state SET applied_version = 1 WHERE asset_id = ? AND stage = 'analyze'`, analyzed.assetID)
	f.requireReported(analyzed, "completed", 1)

	// A failed first read lists the asset at once, so it completes the upload.
	failedOnce := f.ingest("failed-once.jpg")
	f.requireReported(failedOnce, "pending", 0)
	f.exec(`INSERT INTO asset_pipeline_failures (asset_id, stage, source_content_id, pipeline_version, desired_version, failure_count, retry_after, failure_code, updated_at)
		VALUES (?, 'analyze', ?, 'fixture', 1, 1, 1, 'metadata/unreadable', 1)`, failedOnce.assetID, failedOnce.contentID)
	f.requireReported(failedOnce, "completed", 1)

	stopped := f.ingest("stopped.jpg")
	f.exec(`UPDATE asset_pipeline_state SET terminal_error = 'metadata/unreadable' WHERE asset_id = ? AND stage = 'analyze'`, stopped.assetID)
	f.requireReported(stopped, "completed", 1)

	// The other stages (thumbnails, recognition) never hold the upload back.
	f.exec(`UPDATE asset_pipeline_state SET applied_version = 0 WHERE asset_id = ? AND stage <> 'analyze'`, analyzed.assetID)
	f.requireReported(analyzed, "completed", 1)

	// An Asset that left the active library has nothing to wait for.
	trashed := f.ingest("trashed.jpg")
	if err := testutil.SetAssetEntriesState(f.ctx, f.catalog.SQL, trashed.assetID, "trashed"); err != nil {
		t.Fatal(err)
	}
	f.requireReported(trashed, "completed", 0)

	// A failed ingest stays failed.
	failedIngest := f.ingest("failed-ingest.jpg")
	f.exec(`UPDATE catalog_operation_receipts SET state = 'failed', applied_version = 0, terminal_error = 'upload/quarantined' WHERE receipt_id = ?`, failedIngest.receiptID)
	if status := f.status(failedIngest); status.Status != "failed" || !status.Terminal() || !status.Failed {
		t.Fatalf("failed ingest reads as %+v", status)
	}
}
