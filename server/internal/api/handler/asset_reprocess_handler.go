package handler

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"server/internal/api"
	"server/internal/api/dto"
	"server/internal/catalog/catalogtx"
	"server/internal/catalog/dbtypes"
	"server/internal/work/pipeline"
	"server/internal/work/qos"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// ReprocessAsset requests a new fenced asset-pipeline generation.
// @Summary Reprocess asset
// @Description Request catalog-owned analysis, derivative, transcode, and enrichment stages for an asset. Progress is reported from the receipt and desired/applied catalog state.
// @Tags assets
// @Produce json
// @Param id path string true "Asset ID"
// @Param data body dto.ReprocessAssetRequestDTO false "Reprocessing tasks (optional)"
// @Success 200 {object} dto.ReprocessAssetResponseDTO
// @Failure 400 {object} api.ProblemResponse
// @Failure 404 {object} api.ProblemResponse
// @Failure 500 {object} api.ProblemResponse
// @Router /api/v1/assets/{id}/reprocess [post]
func (h *AssetHandler) ReprocessAsset(c *gin.Context) {
	ctx := c.Request.Context()

	// Parse asset ID
	assetIDStr := c.Param("id")
	assetID, err := uuid.Parse(assetIDStr)
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	// Parse request body
	var req dto.ReprocessAssetRequestDTO
	if err := c.ShouldBindJSON(&req); err != nil && err != io.EOF {
		// Allow empty body
		req = dto.ReprocessAssetRequestDTO{}
	}

	// Validate requested product stages. Queue names are not API contracts.
	if len(req.Tasks) > 0 {
		for _, task := range req.Tasks {
			if !isValidReprocessStage(task) {
				api.WriteProblem(c, api.BadRequest(fmt.Errorf("invalid pipeline stage: %s", task)))
				return
			}
		}
	}

	// Read the immutable asset identity once. Reprocessing is a desired-state
	// mutation; product status is derived from the pipeline state and receipt,
	// not from a task map embedded in assets.status.
	asset, err := h.queries.GetAssetByID(ctx, assetID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			api.WriteProblem(c, api.NotFound(err))
			return
		}
		api.WriteProblem(c, api.Internal(err))
		return
	}

	if !ensureOwnerAccess(c, asset.OwnerID, "Authentication required to reprocess this asset", "You don't have permission to reprocess this asset") {
		return
	}

	opened, err := h.locationResolver.OpenAsset(ctx, asset.AssetID)
	if err != nil {
		respondRepositoryResolveError(c, err, "Asset has no available location")
		return
	}
	repositoryID := opened.Catalog.RepoID
	if err := opened.Close(); err != nil {
		api.WriteProblem(c, api.Internal(err))
		return
	}

	_, releaseWork, err := h.repoManager.BeginRepositoryWork(ctx, repositoryID.String(), dbtypes.RepositoryActivityProcessing)
	if err != nil {
		api.WriteProblem(c, api.StatusProblem(http.StatusConflict, err))
		return
	}
	released := false
	defer func() {
		if !released {
			_ = releaseWork()
		}
	}()
	tx, err := h.writer.BeginTx(ctx, catalogtx.OperationAssetReprocess, nil)
	if err != nil {
		api.WriteProblem(c, api.Internal(err))
		return
	}
	defer tx.Rollback()
	stages := requestedAssetStages(req.Tasks, dbtypes.AssetType(asset.Type), len(req.Tasks) == 0 || req.ForceFullRetry)
	receiptID := uuid.New()
	now := time.Now().UTC().UnixMicro()
	if _, err := tx.Raw().ExecContext(ctx, `INSERT INTO catalog_operation_receipts (receipt_id,kind,subject_id,desired_version,state,created_at,updated_at) VALUES (?,?,?,1,'pending',?,?)`, receiptID.String(), "reprocess", assetID.String(), now, now); err != nil {
		api.WriteProblem(c, api.Internal(err))
		return
	}
	if err := pipeline.RequestAssetStagesTx(ctx, tx.Raw(), asset.AssetID, asset.ContentID, stages, pipeline.AssetPipelineVersion, qos.Interactive, receiptID); err != nil {
		api.WriteProblem(c, api.Internal(err))
		return
	}
	if err := tx.Commit(); err != nil {
		api.WriteProblem(c, api.Internal(err))
		return
	}
	if err := releaseWork(); err != nil {
		api.WriteProblem(c, api.Internal(err))
		return
	}
	released = true
	api.JSONOK(c, dto.ReprocessAssetResponseDTO{AssetID: assetID.String(), ReceiptID: receiptID.String(), Status: "queued", Message: "Reprocessing request accepted"})
}

func isValidReprocessStage(stage string) bool {
	switch pipeline.Stage(stage) {
	case pipeline.StageAnalyze, pipeline.StageDerivatives, pipeline.StageTranscode, pipeline.StageEnrich:
		return true
	default:
		return false
	}
}

func requestedAssetStages(requested []string, assetType dbtypes.AssetType, full bool) []pipeline.Stage {
	if !full {
		result := make([]pipeline.Stage, 0, len(requested))
		for _, stage := range requested {
			result = append(result, pipeline.Stage(stage))
		}
		return result
	}
	result := []pipeline.Stage{pipeline.StageAnalyze, pipeline.StageEnrich}
	if assetType == dbtypes.AssetTypePhoto {
		return append(result, pipeline.StageDerivatives)
	}
	if assetType == dbtypes.AssetTypeVideo {
		return append(result, pipeline.StageDerivatives, pipeline.StageTranscode)
	}
	if assetType == dbtypes.AssetTypeAudio {
		return append(result, pipeline.StageTranscode)
	}
	return result
}
