package uploads

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"

	"server/internal/api/httpx"
	"server/internal/auth"
	"server/internal/catalog/repo"
	"server/internal/ingest/upload"
	"server/internal/media/hash"
	"server/internal/storage"
	"server/internal/storage/admission"
	"server/internal/storage/storagestate"
	"server/internal/storage/testfixture"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/google/uuid"
	_ "github.com/mattn/go-sqlite3"
	"github.com/stretchr/testify/require"
)

// newTestAPI serves the upload operations over uploads. A request whose
// Authorization is non-empty is user 7's.
func newTestAPI(t *testing.T, uploads *upload.Service) humatest.TestAPI {
	t.Helper()
	_, api := newTestServer(t, uploads)
	return api
}

// newTestServer is newTestAPI with its handler, for a request whose body
// must reach the operation as it is sent: the test API reads a body whole
// to log it first.
func newTestServer(t *testing.T, uploads *upload.Service) (http.Handler, humatest.TestAPI) {
	t.Helper()
	handler, api := humatest.New(t, httpx.Config())
	api.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) {
		if ctx.Header("Authorization") != "" {
			ctx = huma.WithContext(ctx, httpx.WithPrincipal(ctx.Context(), &auth.UserResponse{UserID: 7, Role: "user"}))
		}
		next(ctx)
	})
	Register(api, Deps{Uploads: uploads})
	return handler, api
}

const signedIn = "Authorization: Bearer x"

// catalogTables opens an in-memory catalog with the tables the precheck and
// receipt reads use.
func catalogTables(t *testing.T) *sql.DB {
	t.Helper()
	database, err := sql.Open("sqlite3", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = database.Close() })
	database.SetMaxOpenConns(1)
	for _, statement := range []string{
		`CREATE TABLE repositories(repo_id TEXT PRIMARY KEY, name TEXT, path TEXT, config TEXT, reachability TEXT, activity TEXT, pause_reason TEXT, last_sync INTEGER, created_at INTEGER, updated_at INTEGER, default_owner_id INTEGER, role TEXT, storage_location_id TEXT, path_case TEXT, path_normalization TEXT)`,
		`CREATE TABLE assets(asset_id TEXT, original_filename TEXT, content_id TEXT, lifecycle_state TEXT NOT NULL DEFAULT 'active')`,
		`CREATE TABLE content_objects(content_id TEXT, full_hash TEXT, file_size INTEGER)`,
		`CREATE TABLE active_asset_occurrences(asset_id TEXT, repository_id TEXT, quick_fingerprint TEXT, file_size INTEGER)`,
		`CREATE TABLE catalog_operation_receipts (receipt_id TEXT PRIMARY KEY, kind TEXT NOT NULL, subject_id TEXT NOT NULL, state TEXT NOT NULL, terminal_error TEXT)`,
		`CREATE TABLE repository_staging_commits (commit_id TEXT PRIMARY KEY, original_filename TEXT NOT NULL, owner_id INTEGER NOT NULL, asset_id TEXT)`,
		`CREATE TABLE media_items(media_item_id TEXT PRIMARY KEY, primary_asset_id TEXT)`,
		`CREATE TABLE media_item_assets(media_item_id TEXT, asset_id TEXT)`,
		`CREATE TABLE asset_pipeline_state(asset_id TEXT, stage TEXT, applied_version INTEGER, terminal_error TEXT)`,
		`CREATE TABLE asset_pipeline_failures(asset_id TEXT, stage TEXT)`,
	} {
		_, err = database.Exec(statement)
		require.NoError(t, err)
	}
	return database
}

func insertRepository(t *testing.T, database *sql.DB, reachability storagestate.RepositoryReachability, activity storagestate.RepositoryActivity, pauseReason string) string {
	t.Helper()
	id := uuid.NewString()
	_, err := database.Exec(
		`INSERT INTO repositories VALUES (?, ?, '/tmp/repo', '{}', ?, ?, ?, 0, 0, 0, 1, 'regular', ?, 'sensitive', 'none')`,
		id, "test-"+id, string(reachability), string(activity), pauseReason, uuid.NewString(),
	)
	require.NoError(t, err)
	return id
}

func queriesOnly(database *sql.DB) *upload.Service {
	queries := repo.New(database)
	return upload.NewService(queries, queries, nil, nil, nil, nil)
}

func TestPrecheckMatchesFullAndQuickFingerprints(t *testing.T) {
	database := catalogTables(t)
	rid := insertRepository(t, database, storagestate.RepositoryReachabilityActive, storagestate.RepositoryActivityIdle, "")
	aid := uuid.NewString()
	_, err := database.Exec(`INSERT INTO assets(asset_id, original_filename, content_id) VALUES (?, 'test.jpg', 'content')`, aid)
	require.NoError(t, err)
	_, err = database.Exec(`INSERT INTO content_objects VALUES ('content','full',42)`)
	require.NoError(t, err)
	_, err = database.Exec(`INSERT INTO active_asset_occurrences VALUES (?,?,'quick',42)`, aid, rid)
	require.NoError(t, err)
	api := newTestAPI(t, queriesOnly(database))

	version := hash.QuickFingerprintVersion
	full := UploadPrecheckFileDTO{Hash: "full", Size: 42}
	quick := UploadPrecheckFileDTO{Hash: "quick", Size: 42, IsQuick: true, FingerprintVersion: &version}
	for _, tc := range []struct {
		name       string
		files      []UploadPrecheckFileDTO
		candidates int
	}{
		{"full only", []UploadPrecheckFileDTO{full}, 1},
		{"quick only", []UploadPrecheckFileDTO{quick}, 1},
		{"mixed", []UploadPrecheckFileDTO{full, quick}, 2},
		{"unknown quick version", []UploadPrecheckFileDTO{{Hash: "quick", Size: 42, IsQuick: true}}, 0},
		{"size mismatch", []UploadPrecheckFileDTO{{Hash: "full", Size: 43}}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := api.Post("/api/v1/assets/precheck", UploadPrecheckRequestDTO{RepositoryID: rid, Files: tc.files})
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			var result UploadPrecheckResponseDTO
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
			require.Len(t, result.Results, len(tc.files))
			require.Equal(t, tc.candidates, result.DuplicateCount)
			for index, value := range result.Results {
				require.Equal(t, tc.files[index].Hash, value.Hash, "results keep the request order")
				require.False(t, value.Duplicate)
				if value.Candidate {
					require.Equal(t, aid, *value.AssetID)
				}
			}
		})
	}

	t.Run("refuses an empty, zero-size, or unhashed candidate", func(t *testing.T) {
		require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/assets/precheck", map[string]any{"repository_id": rid, "files": []any{}}).Code)
		require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/assets/precheck", map[string]any{"repository_id": rid, "files": []any{map[string]any{"hash": "full", "size": 0}}}).Code)
		require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/assets/precheck", map[string]any{"repository_id": rid, "files": []any{map[string]any{"hash": "", "size": 4}}}).Code)
		require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/assets/precheck", map[string]any{"repository_id": "not-a-uuid", "files": []any{map[string]any{"hash": "full", "size": 4}}}).Code)
		require.Equal(t, http.StatusNotFound, api.Post("/api/v1/assets/precheck", map[string]any{"repository_id": uuid.NewString(), "files": []any{map[string]any{"hash": "full", "size": 4}}}).Code)
	})
}

// Upload admission follows the Repository's state: a manual pause or an
// offline Repository refuses uploads with 409, a scan does not.
func TestUploadAdmissionFollowsTheRepositoryState(t *testing.T) {
	database := catalogTables(t)
	api := newTestAPI(t, queriesOnly(database))
	version := hash.QuickFingerprintVersion
	precheck := func(repositoryID string) *httptest.ResponseRecorder {
		return api.Post("/api/v1/assets/precheck", UploadPrecheckRequestDTO{
			RepositoryID: repositoryID,
			Files:        []UploadPrecheckFileDTO{{Hash: "any", Size: 1, IsQuick: true, FingerprintVersion: &version}},
		})
	}

	paused := insertRepository(t, database, storagestate.RepositoryReachabilityActive, storagestate.RepositoryActivityPaused, "manual")
	_, err := queriesOnly(database).ResolveRepository(t.Context(), paused)
	require.ErrorIs(t, err, admission.ErrRepositoryUploadPaused)
	require.Equal(t, http.StatusConflict, precheck(paused).Code)

	scanning := insertRepository(t, database, storagestate.RepositoryReachabilityActive, storagestate.RepositoryActivityScanning, "")
	response := precheck(scanning)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())

	offline := insertRepository(t, database, storagestate.RepositoryReachabilityOffline, storagestate.RepositoryActivityIdle, "")
	_, err = queriesOnly(database).ResolveRepository(t.Context(), offline)
	require.ErrorIs(t, err, storage.ErrRepositoryOffline)
	require.Equal(t, http.StatusConflict, precheck(offline).Code)

	require.True(t, admission.OpenOriginal(storage.Repository{
		Reachability: storagestate.RepositoryReachabilityActive,
		Activity:     storagestate.RepositoryActivityPaused,
		PauseReason:  "manual",
	}).Allowed, "a manual pause still admits opening an original")
}

// The batch upload reads its body as a stream, one part at a time: it
// buffers each part in memory and opens the part's staging file only to
// append a full segment, so a slow client never keeps a lifecycle mutation
// of the Repository waiting.
func TestBatchUploadReleasesTheRepositoryWhileItStreamsTheBody(t *testing.T) {
	fixture := testfixture.NewCatalogRepository(t, "uploads")
	database, repository := fixture.DB, fixture.Repository
	files := storage.NewRepositoryFSFactory(nil, database.Queries)
	staging := storage.NewStagingManager(files)
	handler, _ := newTestServer(t, upload.NewService(database.Queries, database.ReaderQueries, nil, nil, staging, files))

	body, client := io.Pipe()
	form := multipart.NewWriter(client)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/assets/batch?repository_id="+repository.RepoID.String(), body)
	request.Header.Set("Content-Type", form.FormDataContentType())
	request.Header.Set("Authorization", "Bearer x")
	recorder := httptest.NewRecorder()
	served := make(chan struct{})
	go func() {
		defer close(served)
		handler.ServeHTTP(recorder, request)
	}()

	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="single_%s"; filename="photo.jpg"`, uuid.NewString()))
	header.Set("Content-Type", "image/jpeg")
	part, err := form.CreatePart(header)
	require.NoError(t, err)
	// More than the multipart reader buffers while it parses part headers:
	// once this write returns, the handler is copying the part into its
	// staging file, and it stays there while the client sends nothing more.
	_, err = part.Write(bytes.Repeat([]byte{0xff}, 64<<10))
	require.NoError(t, err)
	testfixture.RequireMutationGranted(t, files.AccessCoordinator(), "batch upload streaming the request body", repository.RepoID)

	_ = client.CloseWithError(errors.New("client went away"))
	<-served
	require.Equal(t, http.StatusInternalServerError, recorder.Code, "an aborted upload is the copy failure: %s", recorder.Body.String())
}

func TestBatchUploadRefusesARequestWithoutFiles(t *testing.T) {
	database := catalogTables(t)
	api := newTestAPI(t, queriesOnly(database))
	body := &bytes.Buffer{}
	form := multipart.NewWriter(body)
	require.NoError(t, form.WriteField("note", "no files"))
	require.NoError(t, form.Close())
	response := api.Post("/api/v1/assets/batch", "Content-Type: "+form.FormDataContentType(), body)
	require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
	require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/assets/batch", "Content-Type: application/json", strings.NewReader("{}")).Code)
}

func TestUploadRefusesAFormWithoutAFile(t *testing.T) {
	api := newTestAPI(t, queriesOnly(catalogTables(t)))
	body := &bytes.Buffer{}
	form := multipart.NewWriter(body)
	require.NoError(t, form.WriteField("repository_id", uuid.NewString()))
	require.NoError(t, form.Close())
	response := api.Post("/api/v1/assets", signedIn, "Content-Type: "+form.FormDataContentType(), body)
	require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
}

// receipt records an ingest receipt of owner's upload in state.
func receipt(t *testing.T, database *sql.DB, owner int32, state string, terminalError *string) uuid.UUID {
	t.Helper()
	commitID, receiptID := uuid.New(), uuid.New()
	_, err := database.Exec(`INSERT INTO repository_staging_commits(commit_id, original_filename, owner_id) VALUES (?, ?, ?)`, commitID.String(), "owned.jpg", owner)
	require.NoError(t, err)
	_, err = database.Exec(`INSERT INTO catalog_operation_receipts(receipt_id, kind, subject_id, state, terminal_error) VALUES (?, 'ingest', ?, ?, ?)`, receiptID.String(), commitID.String(), state, terminalError)
	require.NoError(t, err)
	return receiptID
}

// The status read returns only the caller's own ingest receipts.
func TestOperationStatusReadsTheCallersIngestReceipts(t *testing.T) {
	database := catalogTables(t)
	failure := "decode failed"
	owned := receipt(t, database, 7, "completed", nil)
	failed := receipt(t, database, 7, "failed", &failure)
	foreign := receipt(t, database, 8, "completed", nil)
	api := newTestAPI(t, queriesOnly(database))

	response := api.Get("/api/v1/assets/batch/operations?receipt_ids="+owned.String()+","+failed.String()+","+foreign.String(), signedIn)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var result UploadOperationStatusResponseDTO
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
	require.Len(t, result.Operations, 2)
	require.Equal(t, UploadOperationStatusDTO{ReceiptID: owned.String(), FileName: "owned.jpg", Status: "completed", Terminal: true, Success: true}, result.Operations[0])
	require.Equal(t, failed.String(), result.Operations[1].ReceiptID)
	require.True(t, result.Operations[1].Terminal)
	require.False(t, result.Operations[1].Success)
	require.NotNil(t, result.Operations[1].Problem)
	require.Equal(t, "https://lumilio.org/problems/upload/processing-failed", result.Operations[1].Problem.Type)

	require.Equal(t, http.StatusBadRequest, api.Get("/api/v1/assets/batch/operations?receipt_ids="+owned.String()).Code, "an anonymous caller owns no receipt")
	require.Equal(t, http.StatusBadRequest, api.Get("/api/v1/assets/batch/operations?receipt_ids=nope", signedIn).Code)
	require.Equal(t, http.StatusBadRequest, api.Get("/api/v1/assets/batch/operations", signedIn).Code)
}

// event is one server-sent event.
type event struct {
	name string
	data string
}

func events(t *testing.T, body string) []event {
	t.Helper()
	var parsed []event
	for _, block := range strings.Split(strings.TrimSpace(body), "\n\n") {
		lines := strings.Split(block, "\n")
		require.Len(t, lines, 2, block)
		parsed = append(parsed, event{name: strings.TrimPrefix(lines[0], "event: "), data: strings.TrimPrefix(lines[1], "data: ")})
	}
	return parsed
}

// The stream sends the receipts' state as it reads it, and ends with done
// once every requested receipt is terminal.
func TestOperationStreamEndsOnceEveryReceiptIsTerminal(t *testing.T) {
	database := catalogTables(t)
	owned := receipt(t, database, 7, "completed", nil)
	api := newTestAPI(t, queriesOnly(database))

	response := api.Get("/api/v1/assets/batch/operations/stream?receipt_ids="+owned.String(), signedIn)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Equal(t, "text/event-stream", response.Header().Get("Content-Type"))
	require.Equal(t, "no-cache", response.Header().Get("Cache-Control"))
	sent := events(t, response.Body.String())
	require.Len(t, sent, 2)
	require.Equal(t, "operations", sent[0].name)
	require.Equal(t, "done", sent[1].name)
	var done UploadOperationStatusResponseDTO
	require.NoError(t, json.Unmarshal([]byte(sent[1].data), &done))
	require.Len(t, done.Operations, 1)
	require.Equal(t, owned.String(), done.Operations[0].ReceiptID)

	// A caller who owns nothing gets the stream's error event.
	anonymous := api.Get("/api/v1/assets/batch/operations/stream?receipt_ids=" + owned.String())
	require.Equal(t, http.StatusOK, anonymous.Code)
	sent = events(t, anonymous.Body.String())
	require.Len(t, sent, 1)
	require.Equal(t, "error", sent[0].name)
	require.Contains(t, sent[0].data, "upload/processing-failed")

	require.Equal(t, http.StatusBadRequest, api.Get("/api/v1/assets/batch/operations/stream?receipt_ids=", signedIn).Code)
}
