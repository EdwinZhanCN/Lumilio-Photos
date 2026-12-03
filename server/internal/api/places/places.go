package places

import (
	"context"
	"net/http"
	"strings"

	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/places"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// ListLocationClustersInput pages the persisted location clusters.
type ListLocationClustersInput struct {
	Limit        int    `query:"limit" default:"100" minimum:"1" maximum:"1000" doc:"Page size (1-1000)"`
	Offset       int    `query:"offset" default:"0" minimum:"0" maximum:"10000000" doc:"Page offset"`
	RepositoryID string `query:"repository_id" format:"uuid" doc:"Optional repository UUID filter"`
	Geohash      string `query:"geohash" doc:"Optional geohash filter"`
}

// ListLocationClustersOutput is one page of clusters.
type ListLocationClustersOutput struct {
	Body LocationClusterListResponseDTO
}

// ListPlacesInput pages the named places.
type ListPlacesInput struct {
	Limit        int    `query:"limit" default:"100" minimum:"1" maximum:"500" doc:"Page size (1-500)"`
	Offset       int    `query:"offset" default:"0" minimum:"0" maximum:"10000000" doc:"Page offset"`
	RepositoryID string `query:"repository_id" format:"uuid" doc:"Optional repository UUID filter"`
	Query        string `query:"q" doc:"Optional place name search query"`
}

// ListPlacesOutput is one page of named places.
type ListPlacesOutput struct {
	Body PlaceListResponseDTO
}

// RebuildLocationClustersInput scopes the rebuild.
type RebuildLocationClustersInput struct {
	Body RebuildLocationClustersRequestDTO
}

// RebuildLocationClustersOutput is the queued rebuild.
type RebuildLocationClustersOutput struct {
	Body RebuildLocationClustersResponseDTO
}

var problems = []httpx.Problem{
	{Status: http.StatusBadRequest, Description: "Invalid request parameters"},
	{Status: http.StatusInternalServerError, Description: "Internal server error"},
}

// Register adds the location operations to api. The service is used only
// when a request arrives.
func Register(api huma.API, service places.Service) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/locations/clusters",
		Summary:     "Get location clusters",
		Description: "Return paginated persisted photo location clusters with cached labels when available.",
		Tags:        []string{"locations"},
		Guards:      []httpx.Guard{httpx.Initialized, httpx.OptionalAuth},
		Success:     "Location clusters retrieved successfully",
		Problems:    problems,
	}, func(ctx context.Context, input *ListLocationClustersInput) (*ListLocationClustersOutput, error) {
		clusters, total, err := service.ListLocationClusters(ctx, places.ListLocationClustersParams{
			RepositoryID: optional(input.RepositoryID), Geohash: optional(input.Geohash),
			OwnerID: httpx.OwnerScope(ctx), Limit: input.Limit, Offset: input.Offset,
		})
		if err != nil {
			return nil, err
		}
		totalInt := int(total)
		return &ListLocationClustersOutput{Body: LocationClusterListResponseDTO{
			Clusters: ToLocationClusterDTOs(clusters), Total: &totalInt, Limit: input.Limit, Offset: input.Offset,
		}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/locations/places",
		Summary:     "List named places",
		Description: "Return paginated named places grouped from reverse-geocoded location clusters, each with a cover asset and count.",
		Tags:        []string{"locations"},
		Guards:      []httpx.Guard{httpx.Initialized, httpx.OptionalAuth},
		Success:     "Named places retrieved successfully",
		Problems:    problems,
	}, func(ctx context.Context, input *ListPlacesInput) (*ListPlacesOutput, error) {
		items, total, geocodingEnabled, err := service.ListPlaces(ctx, places.ListPlacesParams{
			RepositoryID: optional(input.RepositoryID), OwnerID: httpx.OwnerScope(ctx),
			Query: optional(input.Query), Limit: input.Limit, Offset: input.Offset,
		})
		if err != nil {
			return nil, err
		}
		return &ListPlacesOutput{Body: PlaceListResponseDTO{
			Places: ToPlaceSummaryDTOs(items), Total: int(total), Limit: input.Limit, Offset: input.Offset,
			GeocodingEnabled: geocodingEnabled,
		}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/locations/rebuild",
		Summary:     "Queue location cluster rebuild",
		Description: "Queue a location cluster rebuild for all photos or one repository.",
		Tags:        []string{"locations"},
		Guards:      []httpx.Guard{httpx.Initialized, httpx.OptionalAuth, httpx.Auth, httpx.Admin},
		Success:     "Location cluster rebuild queued successfully",
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "Invalid request body"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, input *RebuildLocationClustersInput) (*RebuildLocationClustersOutput, error) {
		repositoryID := optional(input.Body.RepositoryID)
		if repositoryID != nil {
			if _, err := uuid.Parse(*repositoryID); err != nil {
				return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
			}
		}
		receiptID, err := service.RequestLocationRebuild(ctx, repositoryID, httpx.OwnerScope(ctx))
		if err != nil {
			return nil, err
		}
		return &RebuildLocationClustersOutput{Body: RebuildLocationClustersResponseDTO{
			Status: "queued", Message: "Location cluster rebuild queued successfully",
			ReceiptID: receiptID.String(), RepositoryID: repositoryID,
		}}, nil
	})
}

// optional returns the trimmed value, or nil when it is blank.
func optional(value string) *string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}
