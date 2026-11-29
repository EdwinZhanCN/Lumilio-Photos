package handler

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"server/internal/api/dto"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/storage"
	"server/internal/storage/layout"
	"server/internal/storage/locations"
	"server/internal/storage/repocfg"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type zipTestResolver struct {
	factory    *storage.RepositoryFSFactory
	repository repo.Repository
	paths      map[uuid.UUID]layout.Path
}

func (r *zipTestResolver) OpenAsset(_ context.Context, assetID uuid.UUID) (*locations.OpenedMedia, error) {
	repositoryFS, err := r.factory.OpenContext(context.Background(), r.repository)
	if err != nil {
		return nil, err
	}
	repositoryPath := r.paths[assetID]
	file, err := repositoryFS.OpenMedia(repositoryPath)
	if err != nil {
		_ = repositoryFS.Close()
		return nil, err
	}
	return &locations.OpenedMedia{File: file, Repository: repositoryFS, Catalog: r.repository, Path: repositoryPath}, nil
}

func TestAssetHandlerDownloadAssets_RejectsEmptyAssetIDs(t *testing.T) {
	gin.SetMode(gin.TestMode)

	handler := &AssetHandler{}
	body, err := json.Marshal(dto.DownloadAssetsRequestDTO{
		AssetIDs: []string{},
	})
	require.NoError(t, err)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/assets/download", bytes.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")

	handler.DownloadAssets(ctx)

	require.Equal(t, http.StatusBadRequest, recorder.Code)
}

func TestAssetHandlerDownloadAssets_RejectsInvalidAssetID(t *testing.T) {
	gin.SetMode(gin.TestMode)

	handler := &AssetHandler{}
	body, err := json.Marshal(dto.DownloadAssetsRequestDTO{
		AssetIDs: []string{"not-a-uuid"},
	})
	require.NoError(t, err)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/assets/download", bytes.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")

	handler.DownloadAssets(ctx)

	require.Equal(t, http.StatusBadRequest, recorder.Code)
}

func TestUniqueZipArchiveName_DisambiguatesDuplicates(t *testing.T) {
	seen := map[string]int{}

	require.Equal(t, "IMG_0001.jpg", uniqueZipArchiveName(seen, "IMG_0001.jpg"))
	require.Equal(t, "IMG_0001 (2).jpg", uniqueZipArchiveName(seen, "IMG_0001.jpg"))
	require.Equal(t, "IMG_0001 (3).jpg", uniqueZipArchiveName(seen, "IMG_0001.jpg"))
	require.Equal(t, "asset", uniqueZipArchiveName(seen, "../"))
	require.Equal(t, "asset (2)", uniqueZipArchiveName(seen, ""))
}

func TestAssetHandlerWriteAssetToZip_UsesOriginalFilenames(t *testing.T) {
	tempDir := t.TempDir()
	repositoryID := uuid.New()
	config := repocfg.NewRepositoryConfig("download test")
	config.ID = repositoryID.String()
	require.NoError(t, config.SaveConfigToFile(tempDir))
	repository := repo.Repository{RepoID: repositoryID, Path: tempDir, Reachability: dbtypes.RepositoryReachabilityActive, Config: *config}
	factory := storage.NewRepositoryFSFactory(nil, nil)
	firstPath := filepath.Join(tempDir, "first.bin")
	secondPath := filepath.Join(tempDir, "second.bin")
	require.NoError(t, os.WriteFile(firstPath, []byte("first"), 0o644))
	require.NoError(t, os.WriteFile(secondPath, []byte("second"), 0o644))

	var archive bytes.Buffer
	zipWriter := zip.NewWriter(&archive)
	archiveNames := map[string]int{}

	firstRepositoryPath, err := layout.ParseMedia("first.bin")
	require.NoError(t, err)
	secondRepositoryPath, err := layout.ParseMedia("second.bin")
	require.NoError(t, err)
	firstID, secondID := uuid.New(), uuid.New()
	resolver := &zipTestResolver{factory: factory, repository: repository, paths: map[uuid.UUID]layout.Path{
		firstID: firstRepositoryPath, secondID: secondRepositoryPath,
	}}
	require.NoError(t, writeAssetToZip(context.Background(), resolver, zipWriter, archiveNames, assetDownloadFile{
		asset: repo.Asset{AssetID: firstID, OriginalFilename: "IMG_0001.jpg"},
	}))
	require.NoError(t, writeAssetToZip(context.Background(), resolver, zipWriter, archiveNames, assetDownloadFile{
		asset: repo.Asset{AssetID: secondID, OriginalFilename: "IMG_0001.jpg"},
	}))
	require.NoError(t, zipWriter.Close())

	reader, err := zip.NewReader(bytes.NewReader(archive.Bytes()), int64(archive.Len()))
	require.NoError(t, err)
	require.Len(t, reader.File, 2)
	require.Equal(t, "IMG_0001.jpg", reader.File[0].Name)
	require.Equal(t, "IMG_0001 (2).jpg", reader.File[1].Name)

	firstEntry, err := reader.File[0].Open()
	require.NoError(t, err)
	defer firstEntry.Close()
	firstBytes, err := io.ReadAll(firstEntry)
	require.NoError(t, err)
	require.Equal(t, "first", string(firstBytes))
}
