package places

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/system"
)

// ListPlacesParams configures a paginated listing of named places grouped from
// resolved location clusters.
type ListPlacesParams struct {
	RepositoryID *string
	OwnerID      *int32
	Query        *string
	Limit        int
	Offset       int
}

// PlaceSummary is one human-named place grouping one or more resolved geohash
// clusters, with its cover asset, total active asset count, and centroid.
type PlaceSummary struct {
	PlaceKey          string
	Name              string
	Region            *string
	Country           *string
	AssetCount        int64
	CoverAssetID      *string
	CentroidLatitude  float64
	CentroidLongitude float64
	LatestTakenAt     *time.Time
}

type placeKeyPayload struct {
	Name    string `json:"n"`
	Region  string `json:"r"`
	Country string `json:"c"`
}

// EncodePlaceKey builds a URL-safe canonical key for a named place identity.
func EncodePlaceKey(name, region, country string) string {
	raw, _ := json.Marshal(placeKeyPayload{
		Name:    strings.ToLower(strings.TrimSpace(name)),
		Region:  strings.ToLower(strings.TrimSpace(region)),
		Country: strings.ToLower(strings.TrimSpace(country)),
	})
	return base64.RawURLEncoding.EncodeToString(raw)
}

// DecodePlaceKey decodes a place key into normalized lowercase components.
func DecodePlaceKey(key string) (name, region, country string, err error) {
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(key))
	if err != nil {
		return "", "", "", fmt.Errorf("invalid place_key: %w", err)
	}
	var payload placeKeyPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return "", "", "", fmt.Errorf("invalid place_key payload: %w", err)
	}
	payload.Name = strings.ToLower(strings.TrimSpace(payload.Name))
	if payload.Name == "" {
		return "", "", "", errors.New("invalid place_key: missing name")
	}
	return payload.Name, strings.ToLower(strings.TrimSpace(payload.Region)), strings.ToLower(strings.TrimSpace(payload.Country)), nil
}

func (s *locationService) ListPlaces(ctx context.Context, params ListPlacesParams) ([]PlaceSummary, int64, bool, error) {
	limit := params.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	offset := params.Offset
	if offset < 0 {
		offset = 0
	}

	var repoArg any
	if params.RepositoryID != nil && strings.TrimSpace(*params.RepositoryID) != "" {
		parsed, err := uuid.Parse(strings.TrimSpace(*params.RepositoryID))
		if err != nil {
			return nil, 0, false, fmt.Errorf("invalid repository_id: %w", err)
		}
		repoArg = parsed.String()
	}

	var ownerArg any
	if params.OwnerID != nil {
		ownerArg = *params.OwnerID
	}

	var queryPattern any
	if params.Query != nil && strings.TrimSpace(*params.Query) != "" {
		queryPattern = "%" + strings.ToLower(strings.TrimSpace(*params.Query)) + "%"
	}

	geocodingEnabled := false
	if settingsRow, err := s.queries.GetSettings(ctx); err == nil {
		if geocoding, normErr := system.NormalizeStoredGeocoding(settingsRow); normErr == nil {
			geocodingEnabled = geocoding.IsEnabled()
		}
	}

	rows, err := s.queries.ListNamedPlaces(ctx, repo.ListNamedPlacesParams{
		Offset:       int64(offset),
		Limit:        int64(limit),
		RepositoryID: repoArg,
		OwnerID:      ownerArg,
		QueryPattern: queryPattern,
	})
	if err != nil {
		return nil, 0, geocodingEnabled, fmt.Errorf("list places: %w", err)
	}

	var total int64
	result := make([]PlaceSummary, 0, len(rows))
	for _, row := range rows {
		if total == 0 {
			total = row.TotalCount
		}
		item := PlaceSummary{
			PlaceKey:          EncodePlaceKey(row.Name, row.Region, row.Country),
			Name:              row.Name,
			AssetCount:        row.AssetCount,
			CentroidLatitude:  row.CentroidLatitude,
			CentroidLongitude: row.CentroidLongitude,
		}
		if row.Region != "" && !strings.EqualFold(row.Region, row.Name) {
			r := row.Region
			item.Region = &r
		}
		if row.Country != "" && !strings.EqualFold(row.Country, row.Name) {
			c := row.Country
			item.Country = &c
		}
		if row.CoverAssetID != uuid.Nil {
			id := row.CoverAssetID.String()
			item.CoverAssetID = &id
		}
		var ts dbtypes.Timestamp
		if err := ts.Scan(row.LatestTakenAt); err == nil && ts.Valid {
			t := ts.Time
			item.LatestTakenAt = &t
		}
		result = append(result, item)
	}

	return result, total, geocodingEnabled, nil
}
