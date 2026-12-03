package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"server/internal/api/dto"
	"server/internal/catalog/repo"
	"server/internal/storage"
	"server/internal/storage/layout"
	"server/internal/storage/locations"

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
