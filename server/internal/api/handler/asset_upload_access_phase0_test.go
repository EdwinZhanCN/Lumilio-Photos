package handler

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"server/internal/ingest/upload"
	"server/internal/storage"
	"server/internal/storage/testfixture"
)

// BatchUploadAssets copies each part of the request body into its staging
// file while that file holds a Repository handle, so a slow client keeps a
// lifecycle mutation of the Repository waiting for as long as it streams.
func TestBatchUploadReleasesTheRepositoryWhileItStreamsTheBody(t *testing.T) {
	testfixture.AccessPhase0(t, "Phase 4 closes the staging handle while the request body streams")
	gin.SetMode(gin.TestMode)
	fixture := testfixture.NewCatalogRepository(t, "uploads")
	database, repository := fixture.DB, fixture.Repository
	files := storage.NewRepositoryFSFactory(nil, database.Queries)
	staging := storage.NewStagingManager(files)
	handler := &AssetHandler{
		queries: database.Queries, stagingManager: staging, files: files,
		sessionManager: upload.NewSessionManager(time.Hour, database.Queries, files),
		chunkMerger:    upload.NewChunkMerger(staging), uploadLimiter: make(chan struct{}, 1),
	}

	body, client := io.Pipe()
	form := multipart.NewWriter(client)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/assets/batch?repository_id="+repository.RepoID.String(), body)
	request.Header.Set("Content-Type", form.FormDataContentType())
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = request
	c.Set("user_id", int32(1))
	served := make(chan struct{})
	go func() {
		defer close(served)
		handler.BatchUploadAssets(c)
	}()

	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="single_%s"; filename="photo.jpg"`, uuid.NewString()))
	header.Set("Content-Type", "image/jpeg")
	part, err := form.CreatePart(header)
	if err != nil {
		t.Fatal(err)
	}
	// More than the multipart reader buffers while it parses part headers: once
	// this write returns, the handler is copying the part into its open
	// staging file, and it stays there while the client sends nothing more.
	if _, err := part.Write(bytes.Repeat([]byte{0xff}, 64<<10)); err != nil {
		t.Fatal(err)
	}
	testfixture.RequireMutationGranted(t, files.AccessCoordinator(), "batch upload streaming the request body", repository.RepoID)

	_ = client.CloseWithError(errors.New("client went away"))
	<-served
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("aborted upload answered %d %s, want the copy failure", recorder.Code, recorder.Body.String())
	}
}
