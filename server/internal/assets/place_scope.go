package assets

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"server/internal/catalog/repo"
)

type placeKeyPayload struct {
	Name    string `json:"n"`
	Region  string `json:"r"`
	Country string `json:"c"`
}

func decodePlaceKey(key string) (name, region, country string, err error) {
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

// applyPlaceScope resolves a canonical place_key into matching active asset IDs
// and intersects them with params.Source so every browse, count, and search
// path respects the place constraint identically.
func (s *assetService) applyPlaceScope(ctx context.Context, params QueryAssetsParams) (QueryAssetsParams, error) {
	if params.PlaceKey == nil || strings.TrimSpace(*params.PlaceKey) == "" {
		return params, nil
	}
	nameKey, regionKey, countryKey, err := decodePlaceKey(*params.PlaceKey)
	if err != nil {
		return QueryAssetsParams{}, err
	}
	if s.readQueries == nil {
		params.Source = &AssetSetSource{Kind: AssetSetSourcePlace, AssetIDs: []uuid.UUID{}}
		return params, nil
	}

	var repoArg any
	if params.RepositoryID != nil && strings.TrimSpace(*params.RepositoryID) != "" {
		parsed, parseErr := uuid.Parse(strings.TrimSpace(*params.RepositoryID))
		if parseErr != nil {
			return QueryAssetsParams{}, fmt.Errorf("invalid repository ID: %w", parseErr)
		}
		repoArg = parsed.String()
	}

	var ownerArg any
	if params.OwnerID != nil {
		ownerArg = *params.OwnerID
	}

	ids, err := s.readQueries.ListAssetIDsByPlaceKey(ctx, repo.ListAssetIDsByPlaceKeyParams{
		RepositoryID: repoArg,
		OwnerID:      ownerArg,
		NameKey:      &nameKey,
		RegionKey:    &regionKey,
		CountryKey:   &countryKey,
	})
	if err != nil {
		return QueryAssetsParams{}, fmt.Errorf("resolve place scope: %w", err)
	}

	if params.Source != nil {
		allowed := make(map[uuid.UUID]struct{}, len(ids))
		for _, id := range ids {
			allowed[id] = struct{}{}
		}
		filtered := make([]uuid.UUID, 0, len(params.Source.AssetIDs))
		for _, id := range params.Source.AssetIDs {
			if _, ok := allowed[id]; ok {
				filtered = append(filtered, id)
			}
		}
		ids = filtered
		params.Source = &AssetSetSource{
			Kind:                  params.Source.Kind,
			AssetIDs:              ids,
			PreserveSnapshotOrder: params.Source.PreserveSnapshotOrder,
		}
		return params, nil
	}

	params.Source = &AssetSetSource{Kind: AssetSetSourcePlace, AssetIDs: ids}
	return params, nil
}
