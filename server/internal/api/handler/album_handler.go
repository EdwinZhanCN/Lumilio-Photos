package handler

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"

	"server/internal/api"
	"server/internal/api/dto"
	"server/internal/api/httpx"
	"server/internal/assets"
	"server/internal/catalog/catalogtx"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/lumen"
	"server/internal/search/indexing"
	"server/internal/species"
	"server/internal/system"
	"server/internal/work/pipeline"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func optionalUUIDToString(value any) *string {
	var id uuid.UUID
	switch typed := value.(type) {
	case uuid.NullUUID:
		if !typed.Valid {
			return nil
		}
		id = typed.UUID
	case uuid.UUID:
		id = typed
	case string:
		parsed, err := uuid.Parse(typed)
		if err != nil {
			return nil
		}
		id = parsed
	case []byte:
		parsed, err := uuid.ParseBytes(typed)
		if err != nil {
			return nil
		}
		id = parsed
	default:
		return nil
	}
	if id == uuid.Nil {
		return nil
	}
	text := id.String()
	return &text
}

func optionalDBTime(value dbtypes.Timestamp) *time.Time {
	if !value.Valid {
		return nil
	}

	return &value.Time
}

func int64Position(value int64) *int32 {
	position := int32(value)
	return &position
}

func optionalPosition(value *int32) int64 {
	if value == nil {
		return 0
	}
	return int64(*value)
}

func toAlbumResponseDTO(album dto.AlbumDTO, assetCount int64, displayCoverAssetID *string) dto.GetAlbumResponseDTO {
	return dto.GetAlbumResponseDTO{
		AlbumDTO:            album,
		AssetCount:          assetCount,
		DisplayCoverAssetID: displayCoverAssetID,
	}
}

func toAlbumAssetDTO(row repo.GetAlbumAssetsScopedRow) dto.AlbumAssetDTO {
	return dto.AlbumAssetDTO{
		AssetDTO: dto.ToAssetDTO(repo.Asset{
			AssetID:              row.AssetID,
			OwnerID:              row.OwnerID,
			ContentID:            row.ContentID,
			Type:                 row.Type,
			OriginalFilename:     row.OriginalFilename,
			MimeType:             row.MimeType,
			Width:                row.Width,
			Height:               row.Height,
			Duration:             row.Duration,
			UploadTime:           row.UploadTime,
			TakenTime:            row.TakenTime,
			CaptureOffsetMinutes: row.CaptureOffsetMinutes,
			LifecycleState:       row.LifecycleState,
			SpecificMetadata:     row.SpecificMetadata,
			Rating:               row.Rating,
			Liked:                row.Liked,
			Status:               row.Status,
			UpdatedAt:            row.UpdatedAt,
			GpsLatitude:          row.GpsLatitude,
			GpsLongitude:         row.GpsLongitude,
			GpsGeohash5:          row.GpsGeohash5,
			GpsGeohash7:          row.GpsGeohash7,
			ExifRaw:              row.ExifRaw,
		}),
		Position:  int64Position(row.Position),
		AddedTime: optionalDBTime(row.AddedTime),
	}
}

func toAssetAlbumDTO(row repo.GetAssetAlbumsRow) dto.AssetAlbumDTO {
	return dto.AssetAlbumDTO{
		GetAlbumResponseDTO: dto.GetAlbumResponseDTO{
			AlbumDTO: dto.ToAlbumDTO(repo.Album{
				AlbumID:      row.AlbumID,
				UserID:       row.UserID,
				AlbumName:    row.AlbumName,
				CreatedAt:    row.CreatedAt,
				UpdatedAt:    row.UpdatedAt,
				Description:  row.Description,
				CoverAssetID: row.CoverAssetID,
				AlbumType:    row.AlbumType,
			}),
		},
		Position:  int64Position(row.Position),
		AddedTime: optionalDBTime(row.AddedTime),
	}
}

func toScopedAlbumResponseDTO(row repo.GetAlbumByIDScopedRow) dto.GetAlbumResponseDTO {
	return toAlbumResponseDTO(
		dto.ToAlbumDTO(repo.Album{
			AlbumID:      row.AlbumID,
			UserID:       row.UserID,
			AlbumName:    row.AlbumName,
			CreatedAt:    row.CreatedAt,
			UpdatedAt:    row.UpdatedAt,
			Description:  row.Description,
			CoverAssetID: row.CoverAssetID,
			AlbumType:    row.AlbumType,
		}),
		row.AssetCount,
		optionalUUIDToString(row.DisplayCoverAssetID),
	)
}

func toScopedAlbumListItemDTO(row repo.GetAlbumsByUserScopedRow) dto.GetAlbumResponseDTO {
	return toAlbumResponseDTO(
		dto.ToAlbumDTO(repo.Album{
			AlbumID:      row.AlbumID,
			UserID:       row.UserID,
			AlbumName:    row.AlbumName,
			CreatedAt:    row.CreatedAt,
			UpdatedAt:    row.UpdatedAt,
			Description:  row.Description,
			CoverAssetID: row.CoverAssetID,
			AlbumType:    row.AlbumType,
		}),
		row.AssetCount,
		optionalUUIDToString(row.DisplayCoverAssetID),
	)
}

type AlbumHandler struct {
	albumService    *assets.AlbumService
	queries         *repo.Queries
	writer          *catalogtx.Writer
	settingsService system.SettingsService
	runtimeChecker  lumen.Service
}

// NewAlbumHandler creates a new album handler
func NewAlbumHandler(
	albumService *assets.AlbumService,
	queries *repo.Queries,
	writer *catalogtx.Writer,
	settingsService system.SettingsService,
	runtimeChecker lumen.Service,
) *AlbumHandler {
	return &AlbumHandler{
		albumService:    albumService,
		queries:         queries,
		writer:          writer,
		settingsService: settingsService,
		runtimeChecker:  runtimeChecker,
	}
}

// NewAlbum creates a new album
// @Summary Create a new album
// @Description Create a new album for the authenticated user
// @Tags albums
// @Accept json
// @Produce json
// @Param request body dto.CreateAlbumRequestDTO true "Album creation data"
// @Success 200 {object} dto.GetAlbumResponseDTO "Album created successfully"
// @Failure 400 {object} api.ProblemResponse "Invalid request data"
// @Failure 401 {object} api.ProblemResponse "Unauthorized"
// @Failure 500 {object} api.ProblemResponse "Failed to create album"
// @Router /api/v1/albums [post]
// @Security BearerAuth
func (h *AlbumHandler) NewAlbum(c *gin.Context) {
	// Get user ID from JWT claims (set by auth middleware)
	userID, exists := c.Get(api.UserIDKey)
	if !exists {
		api.WriteProblem(c, api.Unauthorized(errors.New("user ID not found in token")))
		return
	}

	var req dto.CreateAlbumRequestDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	// Create album parameters
	params := repo.CreateAlbumParams{
		UserID:      int32(userID.(int)),
		AlbumName:   req.AlbumName,
		Description: req.Description,
		AlbumType:   repo.AlbumTypeDefault,
	}
	if req.AlbumType != nil {
		params.AlbumType = *req.AlbumType
	}

	// Handle optional cover asset ID
	if req.CoverAssetID != nil && *req.CoverAssetID != "" {
		coverAssetUUID, err := uuid.Parse(*req.CoverAssetID)
		if err != nil {
			api.WriteProblem(c, api.BadRequest(err))
			return
		}
		params.CoverAssetID = uuid.NullUUID{UUID: coverAssetUUID, Valid: true}
	}

	album, err := (*h.albumService).CreateNewAlbum(c.Request.Context(), params)
	if err != nil {
		log.Printf("Failed to create album: %v", err)
		api.WriteProblem(c, api.Internal(err))
		return
	}

	// Get asset count for the new album (should be 0 for new album)
	count, _ := h.queries.GetAlbumAssetCount(c.Request.Context(), album.AlbumID)

	response := toAlbumResponseDTO(
		dto.ToAlbumDTO(album),
		count,
		optionalUUIDToString(album.CoverAssetID),
	)

	api.JSONOK(c, response)
}

// GetAlbum retrieves a specific album by ID
// @Summary Get album by ID
// @Description Retrieve a specific album by its ID
// @Tags albums
// @Accept json
// @Produce json
// @Param id path int true "Album ID"
// @Param repository_id query string false "Optional repository UUID filter"
// @Success 200 {object} dto.GetAlbumResponseDTO "Album retrieved successfully"
// @Failure 400 {object} api.ProblemResponse "Invalid album ID"
// @Failure 404 {object} api.ProblemResponse "Album not found"
// @Router /api/v1/albums/{id} [get]
// @Security BearerAuth
func (h *AlbumHandler) GetAlbum(c *gin.Context) {
	albumIDStr := c.Param("id")
	albumID, err := strconv.ParseInt(albumIDStr, 10, 32)
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	if _, ok := h.getAuthorizedAlbum(c, int32(albumID), "Authentication required to access this album", "You don't have permission to access this album"); !ok {
		return
	}

	repositoryID, ok := parseOptionalRepositoryUUID(c)
	if !ok {
		return
	}

	album, err := h.queries.GetAlbumByIDScoped(c.Request.Context(), repo.GetAlbumByIDScopedParams{
		AlbumID:      int32(albumID),
		RepositoryID: repositoryID,
	})
	if err != nil {
		api.WriteProblem(c, api.NotFound(err))
		return
	}

	api.JSONOK(c, toScopedAlbumResponseDTO(album))
}

// ListAlbums retrieves albums for the authenticated user
// @Summary List albums
// @Description Retrieve a paginated list of albums for the authenticated user
// @Tags albums
// @Accept json
// @Produce json
// @Param limit query int false "Maximum number of results (max 100)" default(20)
// @Param offset query int false "Number of results to skip for pagination" default(0)
// @Param repository_id query string false "Optional repository UUID filter"
// @Success 200 {object} dto.ListAlbumsResponseDTO "Albums retrieved successfully"
// @Failure 400 {object} api.ProblemResponse "Invalid parameters"
// @Failure 401 {object} api.ProblemResponse "Unauthorized"
// @Failure 500 {object} api.ProblemResponse "Failed to retrieve albums"
// @Router /api/v1/albums [get]
// @Security BearerAuth
func (h *AlbumHandler) ListAlbums(c *gin.Context) {
	// Get user ID from JWT claims
	userID, exists := c.Get(api.UserIDKey)
	if !exists {
		api.WriteProblem(c, api.Unauthorized(errors.New("user ID not found in token")))
		return
	}

	// Parse pagination parameters
	limitStr := c.DefaultQuery("limit", "20")
	offsetStr := c.DefaultQuery("offset", "0")

	limit, err := strconv.ParseInt(limitStr, 10, 32)
	if err != nil || limit < 1 {
		limit = 20
	}
	if limit > 100 {
		limit = 100 // Cap at 100 albums per request
	}

	offset, err := strconv.ParseInt(offsetStr, 10, 32)
	if err != nil || offset < 0 {
		offset = 0
	}

	repositoryID, ok := parseOptionalRepositoryUUID(c)
	if !ok {
		return
	}

	totalCount, err := h.queries.CountAlbumsByUserScoped(c.Request.Context(), repo.CountAlbumsByUserScopedParams{
		UserID:       int32(userID.(int)),
		RepositoryID: repositoryID,
	})
	if err != nil {
		log.Printf("Failed to count albums for user %d: %v", userID.(int), err)
		api.WriteProblem(c, api.Internal(err))
		return
	}

	albums, err := h.queries.GetAlbumsByUserScoped(c.Request.Context(), repo.GetAlbumsByUserScopedParams{
		UserID:       int32(userID.(int)),
		RepositoryID: repositoryID,
		Limit:        limit,
		Offset:       offset,
	})
	if err != nil {
		log.Printf("Failed to retrieve albums for user %d: %v", userID.(int), err)
		api.WriteProblem(c, api.Internal(err))
		return
	}

	albumResponses := make([]dto.GetAlbumResponseDTO, len(albums))
	for i, album := range albums {
		albumResponses[i] = toScopedAlbumListItemDTO(album)
	}

	response := dto.ListAlbumsResponseDTO{
		Albums: albumResponses,
		Total:  int(totalCount),
		Limit:  int(limit),
		Offset: int(offset),
	}

	api.JSONOK(c, response)
}

// UpdateAlbum updates an existing album
// @Summary Update album
// @Description Update an existing album's information
// @Tags albums
// @Accept json
// @Produce json
// @Param id path int true "Album ID"
// @Param request body dto.UpdateAlbumRequestDTO true "Album update data"
// @Success 200 {object} dto.GetAlbumResponseDTO "Album updated successfully"
// @Failure 400 {object} api.ProblemResponse "Invalid album ID or request data"
// @Failure 401 {object} api.ProblemResponse "Unauthorized"
// @Failure 403 {object} api.ProblemResponse "Forbidden"
// @Failure 404 {object} api.ProblemResponse "Album not found"
// @Failure 500 {object} api.ProblemResponse "Failed to update album"
// @Router /api/v1/albums/{id} [put]
// @Security BearerAuth
func (h *AlbumHandler) UpdateAlbum(c *gin.Context) {
	albumIDStr := c.Param("id")
	albumID, err := strconv.ParseInt(albumIDStr, 10, 32)
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	var req dto.UpdateAlbumRequestDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	existingAlbum, ok := h.getAuthorizedAlbum(c, int32(albumID), "Authentication required to update this album", "You don't have permission to update this album")
	if !ok {
		return
	}

	// Prepare update parameters with existing values as defaults
	updateParams := repo.UpdateAlbumParams{
		AlbumID:      int32(albumID),
		AlbumName:    existingAlbum.AlbumName,
		Description:  existingAlbum.Description,
		CoverAssetID: existingAlbum.CoverAssetID,
		AlbumType:    existingAlbum.AlbumType,
	}

	// Update fields if provided
	if req.AlbumName != nil {
		updateParams.AlbumName = *req.AlbumName
	}
	if req.Description != nil {
		updateParams.Description = req.Description
	}
	if req.AlbumType != nil {
		updateParams.AlbumType = *req.AlbumType
	}
	if req.CoverAssetID != nil {
		coverAssetUUID, err := uuid.Parse(*req.CoverAssetID)
		if err != nil {
			api.WriteProblem(c, api.BadRequest(err))
			return
		}
		updateParams.CoverAssetID = uuid.NullUUID{UUID: coverAssetUUID, Valid: true}
	}

	ctx := c.Request.Context()
	demotedFromBio := existingAlbum.AlbumType == repo.AlbumTypeBio && updateParams.AlbumType != repo.AlbumTypeBio
	promotedToBio := existingAlbum.AlbumType != repo.AlbumTypeBio && updateParams.AlbumType == repo.AlbumTypeBio
	var updatedAlbum repo.Album
	err = h.writer.Transact(ctx, catalogtx.OperationAlbumMutation, nil, func(tx *sql.Tx) (txErr error) {
		if updatedAlbum, txErr = repo.New(tx).UpdateAlbum(ctx, updateParams); txErr != nil || !demotedFromBio {
			return txErr
		}
		return species.DeletePredictionsLeavingBioAlbumTx(ctx, tx, updateParams.AlbumID)
	})
	if err != nil {
		log.Printf("Failed to update album %d: %v", albumID, err)
		api.WriteProblem(c, api.Internal(err))
		return
	}
	if promotedToBio {
		enqueueMissingBioClipForAlbum(ctx, h.queries, h.writer, h.settingsService, h.runtimeChecker, updatedAlbum)
	}

	// Get asset count for the updated album
	count, err := h.queries.GetAlbumAssetCount(c.Request.Context(), updatedAlbum.AlbumID)
	if err != nil {
		log.Printf("Failed to get asset count for album %d: %v", updatedAlbum.AlbumID, err)
		count = 0
	}

	response := toAlbumResponseDTO(
		dto.ToAlbumDTO(updatedAlbum),
		count,
		optionalUUIDToString(updatedAlbum.CoverAssetID),
	)

	api.JSONOK(c, response)
}

// DeleteAlbum deletes an album
// @Summary Delete album
// @Description Delete an album by its ID
// @Tags albums
// @Accept json
// @Produce json
// @Param id path int true "Album ID"
// @Success 200 {object} httpx.SuccessResponse "Album deleted successfully"
// @Failure 400 {object} api.ProblemResponse "Invalid album ID"
// @Failure 401 {object} api.ProblemResponse "Unauthorized"
// @Failure 403 {object} api.ProblemResponse "Forbidden"
// @Failure 404 {object} api.ProblemResponse "Album not found"
// @Failure 500 {object} api.ProblemResponse "Failed to delete album"
// @Router /api/v1/albums/{id} [delete]
// @Security BearerAuth
func (h *AlbumHandler) DeleteAlbum(c *gin.Context) {
	albumIDStr := c.Param("id")
	albumID, err := strconv.ParseInt(albumIDStr, 10, 32)
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	album, ok := h.getAuthorizedAlbum(c, int32(albumID), "Authentication required to delete this album", "You don't have permission to delete this album")
	if !ok {
		return
	}

	ctx := c.Request.Context()
	err = h.writer.Transact(ctx, catalogtx.OperationAlbumMutation, nil, func(tx *sql.Tx) error {
		if album.AlbumType == repo.AlbumTypeBio {
			if err := species.DeletePredictionsLeavingBioAlbumTx(ctx, tx, album.AlbumID); err != nil {
				return err
			}
		}
		return repo.New(tx).DeleteAlbum(ctx, album.AlbumID)
	})
	if err != nil {
		log.Printf("Failed to delete album %d: %v", albumID, err)
		api.WriteProblem(c, api.Internal(err))
		return
	}

	api.JSONOK(c, httpx.SuccessResponse{Message: "Album deleted successfully"})
}

// GetAlbumAssets retrieves all assets in an album
// @Summary Get assets in album
// @Description Retrieve all assets in a specific album
// @Tags albums
// @Accept json
// @Produce json
// @Param id path int true "Album ID"
// @Param repository_id query string false "Optional repository UUID filter"
// @Success 200 {object} dto.AlbumAssetsResponseDTO "Assets retrieved successfully"
// @Failure 400 {object} api.ProblemResponse "Invalid album ID"
// @Failure 404 {object} api.ProblemResponse "Album not found"
// @Failure 500 {object} api.ProblemResponse "Failed to retrieve album assets"
// @Router /api/v1/albums/{id}/assets [get]
// @Security BearerAuth
func (h *AlbumHandler) GetAlbumAssets(c *gin.Context) {
	albumIDStr := c.Param("id")
	albumID, err := strconv.ParseInt(albumIDStr, 10, 32)
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	repositoryID, ok := parseOptionalRepositoryUUID(c)
	if !ok {
		return
	}

	if _, ok := h.getAuthorizedAlbum(c, int32(albumID), "Authentication required to access this album", "You don't have permission to access this album"); !ok {
		return
	}

	assets, err := h.queries.GetAlbumAssetsScoped(c.Request.Context(), repo.GetAlbumAssetsScopedParams{
		AlbumID:      int32(albumID),
		RepositoryID: repositoryID,
	})
	if err != nil {
		log.Printf("Failed to retrieve assets for album %d: %v", albumID, err)
		api.WriteProblem(c, api.Internal(err))
		return
	}

	items := make([]dto.AlbumAssetDTO, 0, len(assets))
	for _, asset := range assets {
		items = append(items, toAlbumAssetDTO(asset))
	}

	api.JSONOK(c, dto.AlbumAssetsResponseDTO{
		AlbumID: albumID,
		Assets:  items,
		Count:   len(items),
	})
}

// AddAssetToAlbum adds an asset to an album
// @Summary Add asset to album
// @Description Add an asset to a specific album
// @Tags albums
// @Accept json
// @Produce json
// @Param id path int true "Album ID"
// @Param assetId path string true "Asset ID (UUID format)"
// @Param request body dto.AddAssetToAlbumRequestDTO false "Asset position in album"
// @Success 200 {object} httpx.SuccessResponse "Asset added to album successfully"
// @Failure 400 {object} api.ProblemResponse "Invalid album ID or asset ID"
// @Failure 404 {object} api.ProblemResponse "Album not found"
// @Failure 500 {object} api.ProblemResponse "Failed to add asset to album"
// @Router /api/v1/albums/{id}/assets/{assetId} [post]
// @Security BearerAuth
func (h *AlbumHandler) AddAssetToAlbum(c *gin.Context) {
	albumIDStr := c.Param("id")
	albumID, err := strconv.ParseInt(albumIDStr, 10, 32)
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	assetIDStr := c.Param("assetId")
	assetID, err := uuid.Parse(assetIDStr)
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	var req dto.AddAssetToAlbumRequestDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	album, ok := h.getAuthorizedAlbum(c, int32(albumID), "Authentication required to modify this album", "You don't have permission to modify this album")
	if !ok {
		return
	}

	asset, err := h.queries.GetAssetByID(c.Request.Context(), assetID)
	if err != nil {
		api.WriteProblem(c, api.NotFound(err))
		return
	}
	if !ensureOwnerAccess(c, asset.OwnerID, "Authentication required to modify this asset", "You don't have permission to modify this asset") {
		return
	}
	if asset.OwnerID != nil && *asset.OwnerID != album.UserID && !currentUserIsAdmin(c) {
		api.WriteProblem(c, api.Forbidden(errors.New("cross-user album access denied")))
		return
	}

	params := repo.AddAssetToAlbumParams{
		AssetID:  assetID,
		AlbumID:  int32(albumID),
		Position: optionalPosition(req.Position),
	}

	err = h.queries.AddAssetToAlbum(c.Request.Context(), params)
	if err != nil {
		log.Printf("Failed to add asset %s to album %d: %v", assetID, albumID, err)
		api.WriteProblem(c, api.Internal(err))
		return
	}
	enqueueBioClipForAddedAlbumAsset(c.Request.Context(), h.writer, h.settingsService, h.runtimeChecker, *album, asset)

	api.JSONOK(c, httpx.SuccessResponse{Message: "Asset added to album successfully"})
}

// RebuildAlbumBioClip queues BioCLIP processing for missing species predictions in a bio album.
// @Summary Queue BioCLIP for a bio album
// @Description Queue BioCLIP processing for photo assets in a bio album that do not yet have species predictions.
// @Tags albums
// @Accept json
// @Produce json
// @Param id path int true "Album ID"
// @Success 200 {object} dto.RebuildAlbumBioClipResponseDTO "BioCLIP jobs queued successfully"
// @Failure 400 {object} api.ProblemResponse "Invalid album or album type"
// @Failure 401 {object} api.ProblemResponse "Unauthorized"
// @Failure 403 {object} api.ProblemResponse "Forbidden"
// @Failure 404 {object} api.ProblemResponse "Album not found"
// @Failure 503 {object} api.ProblemResponse "BioCLIP unavailable"
// @Router /api/v1/albums/{id}/bioclip/rebuild [post]
// @Security BearerAuth
func (h *AlbumHandler) RebuildAlbumBioClip(c *gin.Context) {
	albumID, err := strconv.ParseInt(c.Param("id"), 10, 32)
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	album, ok := h.getAuthorizedAlbum(c, int32(albumID), "Authentication required to rebuild this album", "You don't have permission to rebuild this album")
	if !ok {
		return
	}
	if album.AlbumType != repo.AlbumTypeBio {
		api.WriteProblem(c, api.BadRequest(errors.New("album is not a bio album")))
		return
	}

	if h.writer == nil {
		api.WriteProblem(c, api.StatusProblem(http.StatusServiceUnavailable, errors.New("catalog writer is not configured")))
		return
	}
	available, err := bioClipRuntimeAvailable(c.Request.Context(), h.settingsService, h.runtimeChecker)
	if err != nil {
		api.WriteProblem(c, api.Internal(err))
		return
	}
	if !available {
		api.WriteProblem(c, api.StatusProblem(http.StatusServiceUnavailable, errors.New("bioclip is unavailable")))
		return
	}

	assets, err := h.queries.ListBioAlbumAssetsMissingSpeciesPredictions(c.Request.Context(), album.AlbumID)
	if err != nil {
		api.WriteProblem(c, api.Internal(err))
		return
	}

	queued, err := pipeline.RequestEnrichForAssets(c.Request.Context(), h.writer, assets)
	if err != nil {
		api.WriteProblem(c, api.Internal(err))
		return
	}

	api.JSONOK(c, dto.RebuildAlbumBioClipResponseDTO{
		Status:       "queued",
		Message:      "BioCLIP processing queued successfully",
		QueuedAssets: queued,
	})
}

// RemoveAssetFromAlbum removes an asset from an album
// @Summary Remove asset from album
// @Description Remove an asset from a specific album
// @Tags albums
// @Accept json
// @Produce json
// @Param id path int true "Album ID"
// @Param assetId path string true "Asset ID (UUID format)"
// @Success 200 {object} httpx.SuccessResponse "Asset removed from album successfully"
// @Failure 400 {object} api.ProblemResponse "Invalid album ID or asset ID"
// @Failure 500 {object} api.ProblemResponse "Failed to remove asset from album"
// @Router /api/v1/albums/{id}/assets/{assetId} [delete]
// @Security BearerAuth
func (h *AlbumHandler) RemoveAssetFromAlbum(c *gin.Context) {
	albumIDStr := c.Param("id")
	albumID, err := strconv.ParseInt(albumIDStr, 10, 32)
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	assetIDStr := c.Param("assetId")
	assetID, err := uuid.Parse(assetIDStr)
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	params := repo.RemoveAssetFromAlbumParams{
		AssetID: assetID,
		AlbumID: int32(albumID),
	}

	album, ok := h.getAuthorizedAlbum(c, int32(albumID), "Authentication required to modify this album", "You don't have permission to modify this album")
	if !ok {
		return
	}

	ctx := c.Request.Context()
	err = h.writer.Transact(ctx, catalogtx.OperationAlbumMutation, nil, func(tx *sql.Tx) error {
		if err := repo.New(tx).RemoveAssetFromAlbum(ctx, params); err != nil || album.AlbumType != repo.AlbumTypeBio {
			return err
		}
		return species.DeletePredictionsOutsideBioAlbumsTx(ctx, tx, params.AssetID)
	})
	if err != nil {
		log.Printf("Failed to remove asset %s from album %d: %v", assetID, albumID, err)
		api.WriteProblem(c, api.Internal(err))
		return
	}

	api.JSONOK(c, httpx.SuccessResponse{Message: "Asset removed from album successfully"})
}

// UpdateAssetPositionInAlbum updates the position of an asset within an album
// @Summary Update asset position in album
// @Description Update the position of an asset within a specific album
// @Tags albums
// @Accept json
// @Produce json
// @Param id path int true "Album ID"
// @Param assetId path string true "Asset ID (UUID format)"
// @Param request body dto.UpdateAssetPositionRequestDTO true "New position data"
// @Success 200 {object} httpx.SuccessResponse "Asset position updated successfully"
// @Failure 400 {object} api.ProblemResponse "Invalid album ID or asset ID"
// @Failure 500 {object} api.ProblemResponse "Failed to update asset position"
// @Router /api/v1/albums/{id}/assets/{assetId}/position [put]
// @Security BearerAuth
func (h *AlbumHandler) UpdateAssetPositionInAlbum(c *gin.Context) {
	albumIDStr := c.Param("id")
	albumID, err := strconv.ParseInt(albumIDStr, 10, 32)
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	assetIDStr := c.Param("assetId")
	assetID, err := uuid.Parse(assetIDStr)
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	var req dto.UpdateAssetPositionRequestDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	params := repo.UpdateAssetPositionInAlbumParams{
		AlbumID:  int32(albumID),
		AssetID:  assetID,
		Position: int64(*req.Position),
	}

	if _, ok := h.getAuthorizedAlbum(c, int32(albumID), "Authentication required to modify this album", "You don't have permission to modify this album"); !ok {
		return
	}

	err = h.queries.UpdateAssetPositionInAlbum(c.Request.Context(), params)
	if err != nil {
		log.Printf("Failed to update asset position in album: %v", err)
		api.WriteProblem(c, api.Internal(err))
		return
	}

	api.JSONOK(c, httpx.SuccessResponse{Message: "Asset position updated successfully"})
}

// GetAssetAlbums retrieves all albums that contain a specific asset
// @Summary Get albums containing asset
// @Description Retrieve all albums that contain a specific asset
// @Tags albums
// @Accept json
// @Produce json
// @Param id path string true "Asset ID (UUID format)"
// @Success 200 {object} dto.AssetAlbumsResponseDTO "Albums retrieved successfully"
// @Failure 400 {object} api.ProblemResponse "Invalid asset ID"
// @Failure 500 {object} api.ProblemResponse "Failed to retrieve asset albums"
// @Router /api/v1/assets/{id}/albums [get]
// @Security BearerAuth
func (h *AlbumHandler) GetAssetAlbums(c *gin.Context) {
	assetIDStr := c.Param("id")
	assetID, err := uuid.Parse(assetIDStr)
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	asset, err := h.queries.GetAssetByID(c.Request.Context(), assetID)
	if err != nil {
		api.WriteProblem(c, api.NotFound(err))
		return
	}
	if !ensureOwnerAccess(c, asset.OwnerID, "Authentication required to access this asset", "You don't have permission to access this asset") {
		return
	}

	albums, err := h.queries.GetAssetAlbums(c.Request.Context(), assetID)
	if err != nil {
		log.Printf("Failed to retrieve albums for asset %s: %v", assetID, err)
		api.WriteProblem(c, api.Internal(err))
		return
	}

	filteredAlbums := albums[:0]
	currentUser, _ := currentUserFromContext(c)
	for _, album := range albums {
		if currentUserIsAdmin(c) || (currentUser != nil && int32(currentUser.UserID) == album.UserID) {
			filteredAlbums = append(filteredAlbums, album)
		}
	}

	items := make([]dto.AssetAlbumDTO, 0, len(filteredAlbums))
	for _, album := range filteredAlbums {
		items = append(items, toAssetAlbumDTO(album))
	}

	api.JSONOK(c, dto.AssetAlbumsResponseDTO{
		AssetID: assetID.String(),
		Albums:  items,
		Count:   len(items),
	})
}

func bioClipRuntimeAvailable(ctx context.Context, settingsService system.SettingsService, lumenService lumen.Service) (bool, error) {
	if settingsService == nil || lumenService == nil {
		return false, nil
	}
	mlConfig, err := settingsService.GetEffectiveMLConfig(ctx)
	if err != nil {
		return false, fmt.Errorf("load ML settings: %w", err)
	}
	return mlConfig.BioCLIPEnabled && indexing.IsTaskRuntimeAvailable(lumenService, indexing.TaskBioCLIP), nil
}

func enqueueBioClipForAddedAlbumAsset(ctx context.Context, writer *catalogtx.Writer, settingsService system.SettingsService, runtimeChecker lumen.Service, album repo.Album, asset repo.Asset) {
	if album.AlbumType != repo.AlbumTypeBio || asset.Type != string(dbtypes.AssetTypePhoto) || writer == nil {
		return
	}
	available, err := bioClipRuntimeAvailable(ctx, settingsService, runtimeChecker)
	if err != nil {
		log.Printf("Failed to check BioCLIP availability for album %d asset %s: %v", album.AlbumID, asset.AssetID.String(), err)
		return
	}
	if !available {
		return
	}
	if _, err := pipeline.RequestEnrichForAssets(ctx, writer, []repo.Asset{asset}); err != nil {
		log.Printf("Failed to queue BioCLIP for album %d asset %s: %v", album.AlbumID, asset.AssetID.String(), err)
	}
}

func enqueueMissingBioClipForAlbum(ctx context.Context, queries *repo.Queries, writer *catalogtx.Writer, settingsService system.SettingsService, runtimeChecker lumen.Service, album repo.Album) {
	if album.AlbumType != repo.AlbumTypeBio || queries == nil || writer == nil {
		return
	}
	available, err := bioClipRuntimeAvailable(ctx, settingsService, runtimeChecker)
	if err != nil || !available {
		return
	}
	assets, err := queries.ListBioAlbumAssetsMissingSpeciesPredictions(ctx, album.AlbumID)
	if err != nil {
		log.Printf("Failed to list BioCLIP candidates for album %d: %v", album.AlbumID, err)
		return
	}
	if _, err := pipeline.RequestEnrichForAssets(ctx, writer, assets); err != nil {
		log.Printf("Failed to queue BioCLIP for album %d: %v", album.AlbumID, err)
	}
}

func (h *AlbumHandler) getAuthorizedAlbum(c *gin.Context, albumID int32, unauthorizedMessage, forbiddenMessage string) (*repo.Album, bool) {
	album, err := h.queries.GetAlbumByID(c.Request.Context(), albumID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			api.WriteProblem(c, api.NotFound(err))
			return nil, false
		}
		api.WriteProblem(c, api.Internal(err))
		return nil, false
	}

	if !ensureOwnerAccess(c, &album.UserID, unauthorizedMessage, forbiddenMessage) {
		return nil, false
	}

	return &album, true
}
