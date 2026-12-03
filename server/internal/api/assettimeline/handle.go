package assettimeline

import (
	"errors"
	"log"
	"strings"

	"github.com/gin-gonic/gin"

	"server/internal/api"
	"server/internal/api/dto"
	"server/internal/assets"
)

// Handle returns monthly bucket counts and offsets for the current browse filter.
// @Summary Query asset timeline buckets
// @Description Returns monthly asset counts and browse-list offsets for the active filter, sort order, stack mode, and viewer timezone.
// @Tags assets
// @Accept json
// @Produce json
// @Param data body dto.AssetTimelineRequestDTO true "Timeline query parameters"
// @Success 200 {object} dto.AssetTimelineResponseDTO "Timeline buckets retrieved successfully"
// @Failure 400 {object} api.ProblemResponse "Invalid request parameters"
// @Failure 500 {object} api.ProblemResponse "Internal server error"
// @Router /api/v1/assets/timeline [post]
func QueryAssetTimeline(c *gin.Context, service assets.Service, scope func(assets.QueryAssetsParams) assets.QueryAssetsParams) {
	var req dto.AssetTimelineRequestDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	if err := validateTimelineRequest(req); err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	if req.SearchType == "" {
		req.SearchType = "filename"
	}
	params, err := Build(req.Query, req.SearchType, req.SortBy, req.ViewerTimezone, req.StackMode, req.Filter, dto.PaginationDTO{Limit: 1, Offset: 0})
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	if scope != nil {
		params = scope(params)
	}
	timeline, err := service.QueryTimelineBuckets(c.Request.Context(), params)
	if err != nil {
		if errors.Is(err, assets.ErrInvalidBrowseFilter) {
			api.WriteProblem(c, api.BadRequest(err))
			return
		}
		log.Printf("Failed to query asset timeline: %v", err)
		api.WriteProblem(c, api.Internal(err))
		return
	}
	buckets := make([]dto.AssetTimelineBucketDTO, 0, len(timeline.Buckets))
	for _, bucket := range timeline.Buckets {
		buckets = append(buckets, dto.AssetTimelineBucketDTO{Month: bucket.Month, Count: bucket.Count, Offset: bucket.Offset})
	}
	api.JSONOK(c, dto.AssetTimelineResponseDTO{Buckets: buckets, TotalVisible: timeline.TotalVisible})
}

func validateTimelineRequest(req dto.AssetTimelineRequestDTO) error {
	if req.SearchType != "" && req.SearchType != "filename" && req.SearchType != "semantic" {
		return errors.New("invalid search type")
	}
	switch strings.ToLower(strings.TrimSpace(req.SortBy)) {
	case "", "recently_added", "date_captured":
	default:
		return errors.New("invalid sort_by")
	}
	switch strings.ToLower(strings.TrimSpace(req.StackMode)) {
	case "", assets.StackModeCollapsed, assets.StackModeExpanded:
	default:
		return errors.New("invalid stack mode")
	}
	return nil
}
