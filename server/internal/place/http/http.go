// Package http is the HTTP edge of the place unit: the three operations of
// the tag locations (GET /api/v1/locations/clusters, GET
// /api/v1/locations/places, POST /api/v1/locations/rebuild), registered
// through huma as the old server registered them (DESIGN 9.1, amendment 483;
// legacy: server/internal/api/places). huma has already checked every
// parameter and the body against the registered types (page bounds, uuid
// format, a required body), so a handler maps its input to the operations of
// internal/place/ops and the answers to the contract's DTOs.
package http

import (
	"errors"
	nethttp "net/http"
	"strings"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/place"
	"lumilio.dev/server/internal/place/ops"
	"lumilio.dev/server/internal/place/store"
)

// Reads is what the Read operations ask: the two lists, each on the reader
// of the request's own read scope, so a read holds no writer (DESIGN 9.3).
// Its production value is *ops.Service, a counted site of 9.3 (U21).
type Reads interface {
	ListClusters(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, q store.ListQuery) (store.ClusterPage, error)
	ListPlaces(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, q store.PlacesQuery) (store.PlacesResult, error)
}

// Writes is what the Write operation asks: the rebuild.
type Writes interface {
	RequestRebuild(dl wait.Deadline, sc owner.Scope, repository string) (store.Rebuilt, error)
}

var (
	_ Reads  = (*ops.Service)(nil)
	_ Writes = (*ops.Service)(nil)
)

// problems are the documented errors of the two lists (legacy:
// server/internal/api/places/places.go:55-58).
var problems = []httpapi.Problem{
	{Status: nethttp.StatusBadRequest, Description: "Invalid request parameters"},
	{Status: nethttp.StatusInternalServerError, Description: "Internal server error"},
}

// Register adds the location operations to api (legacy:
// server/internal/api/places/places.go:60-142). Their gates are gates.tsv's:
// the two lists are OptionalUser, the rebuild Admin.
func Register(api *httpapi.API, reads Reads, writes Writes) {
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/locations/clusters",
		Summary:     "Get location clusters",
		Description: "Return paginated persisted photo location clusters with cached labels when available.",
		Tags:        []string{"locations"},
		Access:      httpapi.Read,
		Success:     "Location clusters retrieved successfully",
		Problems:    problems,
	}, read(reads, listClusters))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/locations/places",
		Summary:     "List named places",
		Description: "Return paginated named places grouped from reverse-geocoded location clusters, each with a cover asset and count.",
		Tags:        []string{"locations"},
		Access:      httpapi.Read,
		Success:     "Named places retrieved successfully",
		Problems:    problems,
	}, read(reads, listPlaces))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/locations/rebuild",
		Summary:     "Queue location cluster rebuild",
		Description: "Queue a location cluster rebuild for all photos or one repository.",
		Tags:        []string{"locations"},
		Access:      httpapi.Write,
		Success:     "Location cluster rebuild queued successfully",
		Problems: []httpapi.Problem{
			{Status: nethttp.StatusBadRequest, Description: "Invalid request body"},
			{Status: nethttp.StatusInternalServerError, Description: "Internal server error"},
		},
	}, write(writes, rebuild))
}

func read[I, O any](reads Reads, f func(Reads, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(reads, c, in) }
}

func write[I, O any](writes Writes, f func(Writes, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(writes, c, in) }
}

// ListLocationClustersInput pages the persisted location clusters (legacy:
// server/internal/api/places/places.go:16-22).
type ListLocationClustersInput struct {
	Limit        int    `query:"limit" default:"100" minimum:"1" maximum:"1000" doc:"Page size (1-1000)"`
	Offset       int    `query:"offset" default:"0" minimum:"0" maximum:"10000000" doc:"Page offset"`
	RepositoryID string `query:"repository_id" format:"uuid" doc:"Optional repository UUID filter"`
	Geohash      string `query:"geohash" doc:"Optional geohash filter"`
}

// ListLocationClustersOutput is one page of clusters (legacy:
// server/internal/api/places/places.go:24-27).
type ListLocationClustersOutput struct {
	Body LocationClusterListResponseDTO
}

// ListPlacesInput pages the named places (legacy:
// server/internal/api/places/places.go:29-35).
type ListPlacesInput struct {
	Limit        int    `query:"limit" default:"100" minimum:"1" maximum:"500" doc:"Page size (1-500)"`
	Offset       int    `query:"offset" default:"0" minimum:"0" maximum:"10000000" doc:"Page offset"`
	RepositoryID string `query:"repository_id" format:"uuid" doc:"Optional repository UUID filter"`
	Query        string `query:"q" doc:"Optional place name search query"`
}

// ListPlacesOutput is one page of named places (legacy:
// server/internal/api/places/places.go:37-40).
type ListPlacesOutput struct {
	Body PlaceListResponseDTO
}

// RebuildLocationClustersInput scopes the rebuild (legacy:
// server/internal/api/places/places.go:42-45).
type RebuildLocationClustersInput struct {
	Body RebuildLocationClustersRequestDTO
}

// RebuildLocationClustersOutput is the queued rebuild (legacy:
// server/internal/api/places/places.go:47-50).
type RebuildLocationClustersOutput struct {
	Body RebuildLocationClustersResponseDTO
}

// LocationClusterDTO is the contract's LocationClusterDTO (legacy:
// server/internal/api/places/types.go:9-24).
type LocationClusterDTO struct {
	ClusterID         string     `json:"cluster_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	RepositoryID      string     `json:"repository_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	Geohash           string     `json:"geohash" example:"9q8yyk8"`
	Precision         int32      `json:"precision" example:"7"`
	CentroidLatitude  float64    `json:"centroid_latitude" example:"37.7749"`
	CentroidLongitude float64    `json:"centroid_longitude" example:"-122.4194"`
	PhotoCount        int32      `json:"photo_count" example:"42"`
	Label             *string    `json:"label,omitempty" example:"San Francisco, California, United States"`
	Country           *string    `json:"country,omitempty" example:"United States"`
	Region            *string    `json:"region,omitempty" example:"California"`
	City              *string    `json:"city,omitempty" example:"San Francisco"`
	Provider          *string    `json:"provider,omitempty" example:"nominatim"`
	GeocodeStatus     string     `json:"geocode_status" example:"resolved"`
	GeocodedAt        *time.Time `json:"geocoded_at,omitempty" example:"2026-02-10T12:00:00Z"`
}

// LocationClusterListResponseDTO is the contract's
// LocationClusterListResponseDTO (legacy:
// server/internal/api/places/types.go:26-31).
type LocationClusterListResponseDTO struct {
	Clusters httpapi.List[LocationClusterDTO] `json:"clusters"`
	Total    *int                             `json:"total,omitempty" example:"150"`
	Limit    int                              `json:"limit" example:"100"`
	Offset   int                              `json:"offset" example:"0"`
}

// PlaceSummaryDTO is the contract's PlaceSummaryDTO (legacy:
// server/internal/api/places/types.go:33-43).
type PlaceSummaryDTO struct {
	PlaceKey          string     `json:"place_key" example:"eyJuIjoia3lvdG8iLCJyIjoia3lvdG8iLCJjIjoiamFwYW4ifQ"`
	Name              string     `json:"name" example:"Kyoto"`
	Region            *string    `json:"region,omitempty" example:"Kyoto Prefecture"`
	Country           *string    `json:"country,omitempty" example:"Japan"`
	AssetCount        int        `json:"asset_count" example:"42"`
	CoverAssetID      *string    `json:"cover_asset_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	CentroidLatitude  float64    `json:"centroid_latitude" example:"35.0116"`
	CentroidLongitude float64    `json:"centroid_longitude" example:"135.7681"`
	LatestTakenAt     *time.Time `json:"latest_taken_at,omitempty" example:"2026-11-18T10:00:00Z"`
}

// PlaceListResponseDTO is the contract's PlaceListResponseDTO (legacy:
// server/internal/api/places/types.go:45-51).
type PlaceListResponseDTO struct {
	Places           httpapi.List[PlaceSummaryDTO] `json:"places"`
	Total            int                           `json:"total" example:"12"`
	Limit            int                           `json:"limit" example:"100"`
	Offset           int                           `json:"offset" example:"0"`
	GeocodingEnabled bool                          `json:"geocoding_enabled" example:"true"`
}

// RebuildLocationClustersRequestDTO is the contract's request (legacy:
// server/internal/api/places/types.go:53-55).
type RebuildLocationClustersRequestDTO struct {
	RepositoryID string `json:"repository_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
}

// RebuildLocationClustersResponseDTO is the contract's response (legacy:
// server/internal/api/places/types.go:57-62).
type RebuildLocationClustersResponseDTO struct {
	Status       string  `json:"status" example:"queued"`
	Message      string  `json:"message" example:"Location cluster rebuild queued successfully"`
	ReceiptID    string  `json:"receipt_id" example:"21a0a629-7329-4623-9f0c-a53b99878edc"`
	RepositoryID *string `json:"repository_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
}

// repositoryFilter is the optional repository_id: trimmed, none when blank;
// huma has checked its format, and a value that still does not parse is a
// bad request.
func repositoryFilter(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	v, err := id.Parse(raw)
	if err != nil {
		return "", httpapi.BadRequest(err)
	}
	return v.String(), nil
}

// listClusters and listPlaces answer a signed-in caller only (amendment 567,
// DESIGN 6.3): an anonymous one, an unverifiable token included, gets the old
// httpx.RequirePrincipal refusal before anything is read; a user reads their
// own, an administrator every owner's, both in c.Read.Scope.
func listClusters(reads Reads, c *httpapi.Call, in *ListLocationClustersInput) (*ListLocationClustersOutput, error) {
	if _, err := c.RequirePrincipal(); err != nil {
		return nil, err
	}
	repo, err := repositoryFilter(in.RepositoryID)
	if err != nil {
		return nil, err
	}
	page, err := reads.ListClusters(c.Read.Reader, c.Deadline(wait.ReadSnapshot), c.Read.Scope,
		store.ListQuery{Repository: repo, Geohash: strings.TrimSpace(in.Geohash), Limit: in.Limit, Offset: in.Offset})
	if err != nil {
		return nil, err
	}
	total := int(page.Total)
	out := LocationClusterListResponseDTO{Clusters: make(httpapi.List[LocationClusterDTO], 0, len(page.Clusters)), Total: &total, Limit: in.Limit, Offset: in.Offset}
	for _, cl := range page.Clusters {
		out.Clusters = append(out.Clusters, clusterDTO(cl))
	}
	return &ListLocationClustersOutput{Body: out}, nil
}

func clusterDTO(cl place.Cluster) LocationClusterDTO {
	return LocationClusterDTO{
		ClusterID: cl.ID, RepositoryID: cl.Repository, Geohash: cl.Geohash, Precision: cl.Precision,
		CentroidLatitude: cl.Latitude, CentroidLongitude: cl.Longitude, PhotoCount: cl.PhotoCount,
		Label: cl.Label, Country: cl.Country, Region: cl.Region, City: cl.City, Provider: cl.Provider,
		GeocodeStatus: string(cl.Status), GeocodedAt: cl.GeocodedAt,
	}
}

func listPlaces(reads Reads, c *httpapi.Call, in *ListPlacesInput) (*ListPlacesOutput, error) {
	if _, err := c.RequirePrincipal(); err != nil {
		return nil, err
	}
	repo, err := repositoryFilter(in.RepositoryID)
	if err != nil {
		return nil, err
	}
	res, err := reads.ListPlaces(c.Read.Reader, c.Deadline(wait.ReadSnapshot), c.Read.Scope,
		store.PlacesQuery{Repository: repo, Query: strings.TrimSpace(in.Query), Limit: in.Limit, Offset: in.Offset})
	if err != nil {
		return nil, err
	}
	out := PlaceListResponseDTO{Places: make(httpapi.List[PlaceSummaryDTO], 0, len(res.Places)), Total: int(res.Total),
		Limit: in.Limit, Offset: in.Offset, GeocodingEnabled: res.GeocodingEnabled}
	for _, p := range res.Places {
		out.Places = append(out.Places, PlaceSummaryDTO{
			PlaceKey: p.Key, Name: p.Name, Region: p.Region, Country: p.Country, AssetCount: int(p.AssetCount),
			CoverAssetID: p.CoverAsset, CentroidLatitude: p.Latitude, CentroidLongitude: p.Longitude, LatestTakenAt: p.LatestTakenAt,
		})
	}
	return &ListPlacesOutput{Body: out}, nil
}

func rebuild(writes Writes, c *httpapi.Call, in *RebuildLocationClustersInput) (*RebuildLocationClustersOutput, error) {
	// The legacy handler parses the trimmed text, and then uses the trimmed text as written.
	repository := strings.TrimSpace(in.Body.RepositoryID)
	if repository != "" {
		if _, err := id.Parse(repository); err != nil {
			return nil, httpapi.BadRequest(err)
		}
	}
	if c.Principal == nil {
		return nil, problem.Refuse(problem.AboutInternalServerError, errors.New("a rebuild reached its handler with no principal"))
	}
	r, err := writes.RequestRebuild(c.Deadline(wait.WriteForeground), c.Principal.Scope(), repository)
	if err != nil {
		return nil, err
	}
	out := RebuildLocationClustersResponseDTO{Status: "queued", Message: "Location cluster rebuild queued successfully", ReceiptID: r.Receipt.String()}
	if repository != "" {
		out.RepositoryID = &repository
	}
	return &RebuildLocationClustersOutput{Body: out}, nil
}
