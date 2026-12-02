package handler

import (
	"log"
	"strings"

	"server/internal/api"
	"server/internal/api/dto"
	"server/internal/places"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type LocationHandler struct{ locationService places.Service }

func NewLocationHandler(locationService places.Service) *LocationHandler {
	return &LocationHandler{locationService: locationService}
}

func parseLocationScope(c *gin.Context, maxLimit int, extraKey string) (int, int, *string, *string, bool) {
	limit, err := parseIntQueryWithRange(c, "limit", 100, 1, maxLimit)
	if err == nil {
		var offset int
		offset, err = parseIntQueryWithRange(c, "offset", 0, 0, 10000000)
		if err == nil {
			var repoID, extra *string
			if raw := strings.TrimSpace(c.Query("repository_id")); raw != "" {
				if _, err = uuid.Parse(raw); err == nil {
					repoID = &raw
				}
			}
			if err == nil {
				if raw := strings.TrimSpace(c.Query(extraKey)); raw != "" {
					extra = &raw
				}
				return limit, offset, repoID, extra, true
			}
		}
	}
	api.WriteProblem(c, api.BadRequest(err))
	return 0, 0, nil, nil, false
}

// ListLocationClusters returns persisted geohash location clusters.
// @Summary Get location clusters
// @Description Return paginated persisted photo location clusters with cached labels when available.
// @Tags locations
// @Accept json
// @Produce json
// @Param limit query int false "Page size (1-1000)" default(100)
// @Param offset query int false "Page offset" default(0)
// @Param repository_id query string false "Optional repository UUID filter"
// @Param geohash query string false "Optional geohash filter"
// @Success 200 {object} dto.LocationClusterListResponseDTO "Location clusters retrieved successfully"
// @Failure 400 {object} api.ProblemResponse "Invalid request parameters"
// @Failure 500 {object} api.ProblemResponse "Internal server error"
// @Router /api/v1/locations/clusters [get]
func (h *LocationHandler) ListLocationClusters(c *gin.Context) {
	limit, offset, repositoryID, geohash, ok := parseLocationScope(c, 1000, "geohash")
	if !ok {
		return
	}
	clusters, total, err := h.locationService.ListLocationClusters(c.Request.Context(), applyLocationClusterOwnershipScope(c, places.ListLocationClustersParams{
		RepositoryID: repositoryID, Geohash: geohash, Limit: limit, Offset: offset,
	}))
	if err != nil {
		log.Printf("Failed to query location clusters: %v", err)
		api.WriteProblem(c, api.Internal(err))
		return
	}
	totalInt := int(total)
	api.JSONOK(c, dto.LocationClusterListResponseDTO{
		Clusters: dto.ToLocationClusterDTOs(clusters), Total: &totalInt, Limit: limit, Offset: offset,
	})
}

// ListPlaces returns named places grouped from resolved location clusters.
// @Summary List named places
// @Description Return paginated named places grouped from reverse-geocoded location clusters, each with a cover asset and count.
// @Tags locations
// @Accept json
// @Produce json
// @Param limit query int false "Page size (1-500)" default(100)
// @Param offset query int false "Page offset" default(0)
// @Param repository_id query string false "Optional repository UUID filter"
// @Param q query string false "Optional place name search query"
// @Success 200 {object} dto.PlaceListResponseDTO "Named places retrieved successfully"
// @Failure 400 {object} api.ProblemResponse "Invalid request parameters"
// @Failure 500 {object} api.ProblemResponse "Internal server error"
// @Router /api/v1/locations/places [get]
func (h *LocationHandler) ListPlaces(c *gin.Context) {
	limit, offset, repositoryID, query, ok := parseLocationScope(c, 500, "q")
	if !ok {
		return
	}
	items, total, geocodingEnabled, err := h.locationService.ListPlaces(c.Request.Context(), places.ListPlacesParams{
		RepositoryID: repositoryID, OwnerID: ownerScopeID(c), Query: query, Limit: limit, Offset: offset,
	})
	if err != nil {
		log.Printf("Failed to query named places: %v", err)
		api.WriteProblem(c, api.Internal(err))
		return
	}
	api.JSONOK(c, dto.PlaceListResponseDTO{
		Places: dto.ToPlaceSummaryDTOs(items), Total: int(total), Limit: limit, Offset: offset, GeocodingEnabled: geocodingEnabled,
	})
}

// RebuildLocationClusters queues a location cluster rebuild.
// @Summary Queue location cluster rebuild
// @Description Queue a location cluster rebuild for all photos or one repository.
// @Tags locations
// @Accept json
// @Produce json
// @Param request body dto.RebuildLocationClustersRequestDTO false "Rebuild request"
// @Success 200 {object} dto.RebuildLocationClustersResponseDTO "Location cluster rebuild queued successfully"
// @Failure 400 {object} api.ProblemResponse "Invalid request body"
// @Failure 500 {object} api.ProblemResponse "Internal server error"
// @Router /api/v1/locations/rebuild [post]
func (h *LocationHandler) RebuildLocationClusters(c *gin.Context) {
	var req dto.RebuildLocationClustersRequestDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	var repositoryID *string
	if raw := strings.TrimSpace(req.RepositoryID); raw != "" {
		if _, err := uuid.Parse(raw); err != nil {
			api.WriteProblem(c, api.BadRequest(err))
			return
		}
		repositoryID = &raw
	}
	receiptID, err := h.locationService.RequestLocationRebuild(c.Request.Context(), repositoryID, ownerScopeID(c))
	if err != nil {
		log.Printf("Failed to enqueue location cluster rebuild: %v", err)
		api.WriteProblem(c, api.Internal(err))
		return
	}
	api.JSONOK(c, dto.RebuildLocationClustersResponseDTO{
		Status: "queued", Message: "Location cluster rebuild queued successfully", ReceiptID: receiptID.String(), RepositoryID: repositoryID,
	})
}
