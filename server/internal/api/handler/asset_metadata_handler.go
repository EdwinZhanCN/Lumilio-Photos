package handler

import (
	"log"
	"server/internal/api"
	"server/internal/api/assetquery"
	"server/internal/api/dto"
	"server/internal/assets"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// GetTagSummaries returns a browsable, count/cover-enriched tag vocabulary
// @Summary List tag summaries
// @Description List manual and AI/system tags with usage counts and covers, for the Tags collection view
// @Tags assets
// @Produce json
// @Param repository_id query string false "Optional repository UUID filter"
// @Param source query string false "Optional tag source filter (e.g. manual, zeroshot)"
// @Param q query string false "Search query (substring match on tag name)"
// @Param limit query int false "Max results" default(50)
// @Param offset query int false "Result offset" default(0)
// @Success 200 {object} dto.TagSummaryListResponseDTO "Tag summaries retrieved successfully"
// @Failure 400 {object} api.ProblemResponse "Invalid request parameters"
// @Failure 500 {object} api.ProblemResponse "Internal server error"
// @Router /api/v1/assets/tag-summaries [get]
func (h *AssetHandler) GetTagSummaries(c *gin.Context) {
	var repositoryID *string
	if rawRepoID := strings.TrimSpace(c.Query("repository_id")); rawRepoID != "" {
		if _, err := uuid.Parse(rawRepoID); err != nil {
			api.WriteProblem(c, api.BadRequest(err))
			return
		}
		repositoryID = &rawRepoID
	}

	var source *string
	if rawSource := strings.TrimSpace(c.Query("source")); rawSource != "" {
		source = &rawSource
	}

	var query *string
	if rawQuery := strings.TrimSpace(c.Query("q")); rawQuery != "" {
		query = &rawQuery
	}

	limit, err := parseIntQueryWithRange(c, "limit", 50, 1, 500)
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	offset, err := parseIntQueryWithRange(c, "offset", 0, 0, 10000000)
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	summaries, err := h.assetService.ListTagSummaries(c.Request.Context(), ownerScopeID(c), repositoryID, source, query, limit, offset)
	if err != nil {
		log.Printf("Failed to list tag summaries: %v", err)
		api.WriteProblem(c, api.Internal(err))
		return
	}

	items := make([]dto.TagSummaryDTO, len(summaries))
	for i, summary := range summaries {
		items[i] = dto.TagSummaryDTO{
			TagID:        summary.TagID,
			TagName:      summary.TagName,
			Source:       summary.Source,
			AssetCount:   summary.AssetCount,
			CoverAssetID: summary.CoverAssetID,
			LastUsedAt:   summary.LastUsedAt,
		}
	}
	api.JSONOK(c, dto.TagSummaryListResponseDTO{Tags: items})
}

// GetFolders lists immediate child folders under a repository-relative parent path
// @Summary List folder summaries
// @Description List immediate child folders of a repository-relative path, with recursive asset counts and covers, for the Folders collection view
// @Tags assets
// @Produce json
// @Param repository_id query string false "Optional repository UUID filter"
// @Param path query string false "Repository-relative parent folder path (empty for root)"
// @Success 200 {object} dto.FolderListResponseDTO "Folder summaries retrieved successfully"
// @Failure 400 {object} api.ProblemResponse "Invalid request parameters"
// @Failure 500 {object} api.ProblemResponse "Internal server error"
// @Router /api/v1/assets/folders [get]
func (h *AssetHandler) GetFolders(c *gin.Context) {
	var repositoryID *string
	if rawRepoID := strings.TrimSpace(c.Query("repository_id")); rawRepoID != "" {
		if _, err := uuid.Parse(rawRepoID); err != nil {
			api.WriteProblem(c, api.BadRequest(err))
			return
		}
		repositoryID = &rawRepoID
	}

	parentPath := assetquery.NormalizeFolderPath(c.Query("path"))

	summaries, err := h.assetService.ListFolderSummaries(c.Request.Context(), ownerScopeID(c), repositoryID, parentPath)
	if err != nil {
		log.Printf("Failed to list folder summaries: %v", err)
		api.WriteProblem(c, api.Internal(err))
		return
	}

	items := make([]dto.FolderSummaryDTO, len(summaries))
	for i, summary := range summaries {
		items[i] = folderSummaryToDTO(summary)
	}
	api.JSONOK(c, dto.FolderListResponseDTO{Folders: items, ParentPath: parentPath})
}

// GetFolderSummary returns aggregate stats for one repository-relative folder
// @Summary Get one folder summary
// @Description Get recursive asset counts, date range, and cover for one repository-relative folder path, for the Folder detail header
// @Tags assets
// @Produce json
// @Param repository_id query string true "Repository UUID"
// @Param path query string false "Repository-relative folder path (empty for root)"
// @Success 200 {object} dto.FolderSummaryDTO "Folder summary retrieved successfully"
// @Failure 400 {object} api.ProblemResponse "Invalid request parameters"
// @Failure 500 {object} api.ProblemResponse "Internal server error"
// @Router /api/v1/assets/folders/summary [get]
func (h *AssetHandler) GetFolderSummary(c *gin.Context) {
	repositoryID := strings.TrimSpace(c.Query("repository_id"))
	if _, err := uuid.Parse(repositoryID); err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	folderPath := assetquery.NormalizeFolderPath(c.Query("path"))

	summary, err := h.assetService.GetFolderSummary(c.Request.Context(), ownerScopeID(c), repositoryID, folderPath)
	if err != nil {
		log.Printf("Failed to get folder summary: %v", err)
		api.WriteProblem(c, api.Internal(err))
		return
	}

	api.JSONOK(c, folderSummaryToDTO(summary))
}

func folderSummaryToDTO(summary assets.FolderSummary) dto.FolderSummaryDTO {
	return dto.FolderSummaryDTO{
		RepositoryID:   summary.RepositoryID,
		RepositoryName: summary.RepositoryName,
		FolderPath:     summary.FolderPath,
		DisplayName:    summary.DisplayName,
		Depth:          summary.Depth,
		AssetCount:     summary.AssetCount,
		PhotoCount:     summary.PhotoCount,
		VideoCount:     summary.VideoCount,
		AudioCount:     summary.AudioCount,
		DateStart:      summary.DateStart,
		DateEnd:        summary.DateEnd,
		CoverAssetID:   summary.CoverAssetID,
	}
}
