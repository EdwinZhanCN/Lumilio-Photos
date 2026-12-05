package places

import (
	"time"

	"server/internal/places"
)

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

type LocationClusterListResponseDTO struct {
	Clusters []LocationClusterDTO `json:"clusters"`
	Total    *int                 `json:"total,omitempty" example:"150"`
	Limit    int                  `json:"limit" example:"100"`
	Offset   int                  `json:"offset" example:"0"`
}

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

type PlaceListResponseDTO struct {
	Places           []PlaceSummaryDTO `json:"places"`
	Total            int               `json:"total" example:"12"`
	Limit            int               `json:"limit" example:"100"`
	Offset           int               `json:"offset" example:"0"`
	GeocodingEnabled bool              `json:"geocoding_enabled" example:"true"`
}

type RebuildLocationClustersRequestDTO struct {
	RepositoryID string `json:"repository_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
}

type RebuildLocationClustersResponseDTO struct {
	Status       string  `json:"status" example:"queued"`
	Message      string  `json:"message" example:"Location cluster rebuild queued successfully"`
	ReceiptID    string  `json:"receipt_id" example:"21a0a629-7329-4623-9f0c-a53b99878edc"`
	RepositoryID *string `json:"repository_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
}

func ToLocationClusterDTOs(clusters []places.LocationCluster) []LocationClusterDTO {
	dtos := make([]LocationClusterDTO, 0, len(clusters))
	for _, c := range clusters {
		dtos = append(dtos, LocationClusterDTO{
			ClusterID:         c.ClusterID,
			RepositoryID:      c.RepositoryID,
			Geohash:           c.Geohash,
			Precision:         c.Precision,
			CentroidLatitude:  c.CentroidLatitude,
			CentroidLongitude: c.CentroidLongitude,
			PhotoCount:        c.PhotoCount,
			Label:             c.Label,
			Country:           c.Country,
			Region:            c.Region,
			City:              c.City,
			Provider:          c.Provider,
			GeocodeStatus:     c.GeocodeStatus,
			GeocodedAt:        c.GeocodedAt,
		})
	}
	return dtos
}

func ToPlaceSummaryDTOs(items []places.PlaceSummary) []PlaceSummaryDTO {
	dtos := make([]PlaceSummaryDTO, 0, len(items))
	for _, item := range items {
		dtos = append(dtos, PlaceSummaryDTO{
			PlaceKey:          item.PlaceKey,
			Name:              item.Name,
			Region:            item.Region,
			Country:           item.Country,
			AssetCount:        int(item.AssetCount),
			CoverAssetID:      item.CoverAssetID,
			CentroidLatitude:  item.CentroidLatitude,
			CentroidLongitude: item.CentroidLongitude,
			LatestTakenAt:     item.LatestTakenAt,
		})
	}
	return dtos
}
