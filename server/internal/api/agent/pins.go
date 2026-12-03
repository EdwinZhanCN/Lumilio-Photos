package agent

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"server/internal/agent/pins"
	"server/internal/agent/ref"
	"server/internal/api/assetquery"
	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/assets"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/search/indexing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

var pinNotFound = httpx.Problem{Status: http.StatusNotFound, Description: "Pin not found"}

type createPinInput struct{ Body CreateAgentPinRequest }

type pinOutput struct{ Body AgentPinDTO }

type pinsOutput struct{ Body []AgentPinDTO }

type pinInput struct {
	ID string `path:"id" doc:"Pin ID"`
}

type pinAssetsInput struct {
	ID string `path:"id" doc:"Pin ID"`
	Page
}

type pinQueryInput struct {
	ID   string `path:"id" doc:"Pin ID"`
	Body assetquery.AssetQueryRequestDTO
}

type pinQueryOutput struct {
	Body assetquery.QueryAssetsResponseDTO
}

type pinSearchInput struct {
	ID   string `path:"id" doc:"Pin ID"`
	Body assetquery.SearchAssetsRequestDTO
}

type pinSearchOutput struct {
	Body assetquery.SearchAssetsResponseDTO
}

type layoutInput struct{ Body UpdateAgentPinLayoutRequest }

type updatePinInput struct {
	ID   string `path:"id" doc:"Pin ID"`
	Body UpdateAgentPinRequest
}

type successOutput struct{ Body httpx.SuccessResponse }

// registerPins registers the pin board. The literal /pins/layout path
// comes before /pins/{id}, for a router that matches in registration order.
func registerPins(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/agent/pins",
		Summary:     "Pin an Agent Ref",
		Description: "Copy a session ref into a durable board widget. Live mode replays the producing plan on hydration when replayable; otherwise the pin freezes the snapshot.",
		Tags:        []string{"agent"},
		Guards:      guards,
		Problems:    []httpx.Problem{invalid, unauthorized, {Status: http.StatusNotFound, Description: "Ref not found"}},
	}, func(ctx context.Context, input *createPinInput) (*pinOutput, error) {
		user, err := httpx.RequirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		request := input.Body
		params := pins.CreateParams{
			UserID:   int32(user.UserID),
			ThreadID: request.ThreadID,
			RefID:    request.RefID,
			Title:    request.Title,
			Widget:   request.Widget,
			Mode:     request.Mode,
		}
		if request.Layout != nil {
			params.Layout = pins.Layout{X: request.Layout.X, Y: request.Layout.Y, W: request.Layout.W, H: request.Layout.H}
		}
		pin, err := deps.Pins.CreateFromRef(ctx, params)
		if errors.Is(err, pins.ErrNotFound) {
			return nil, notFound(ctx, err)
		}
		if err != nil {
			return nil, err
		}
		return &pinOutput{Body: toAgentPinDTO(pin)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/agent/pins",
		Summary:     "List Agent Pins",
		Description: "List all pinned widgets for the current user, in creation order.",
		Tags:        []string{"agent"},
		Guards:      guards,
		Problems:    []httpx.Problem{unauthorized},
	}, func(ctx context.Context, _ *struct{}) (*pinsOutput, error) {
		user, err := httpx.RequirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		rows, err := deps.Pins.List(ctx, int32(user.UserID))
		if err != nil {
			return nil, err
		}
		out := make([]AgentPinDTO, 0, len(rows))
		for _, pin := range rows {
			out = append(out, toAgentPinDTO(pin))
		}
		return &pinsOutput{Body: out}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPatch,
		Path:        "/api/v1/agent/pins/layout",
		Summary:     "Update Agent Pin Layout",
		Description: "Persist the board grid placement for one or more pins. An entry whose pin_id is not a UUID is skipped.",
		Tags:        []string{"agent"},
		Guards:      guards,
		Problems:    []httpx.Problem{invalid, unauthorized},
	}, func(ctx context.Context, input *layoutInput) (*successOutput, error) {
		user, err := httpx.RequirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		for _, item := range input.Body.Layouts {
			pinID, err := uuid.Parse(item.PinID)
			if err != nil {
				continue
			}
			if err := deps.Pins.UpdateLayout(ctx, int32(user.UserID), pinID,
				pins.Layout{X: item.X, Y: item.Y, W: item.W, H: item.H}); err != nil {
				return nil, err
			}
		}
		return &successOutput{Body: httpx.SuccessResponse{Message: "Pin layout updated"}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/agent/pins/{id}",
		Summary:     "Get Agent Pin Metadata",
		Description: "Get metadata and facet summary for a pinned widget. Frozen pins serve the stored snapshot; live pins replay their plan before facets are computed.",
		Tags:        []string{"agent"},
		Guards:      guards,
		Problems:    []httpx.Problem{unauthorized, pinNotFound},
	}, func(ctx context.Context, input *pinInput) (*pinOutput, error) {
		user, err := httpx.RequirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		userID := int32(user.UserID)
		pinID, err := uuid.Parse(input.ID)
		if err != nil {
			return nil, notFound(ctx, err)
		}
		pin, ids, hydration, err := deps.Pins.AssetIDsWithMeta(ctx, userID, pinID)
		if err != nil {
			return nil, notFound(ctx, err)
		}
		facetSummary, err := deps.Libraries.ForUser(userID).BuildFacets(ctx, &ref.Ref{
			ID:       pinID.String(),
			AssetIDs: ids,
			Scope:    ref.Scope{UserID: userID},
		})
		if err != nil {
			return nil, err
		}
		out := toAgentPinDTO(pin)
		out.Count = len(ids)
		out.Facets = ToAgentRefFacetsDTO(facetSummary)
		out.HydrationSource = hydration.Source
		out.FallbackReason = hydration.FallbackReason
		out.LastSuccessfulRefreshAt = hydration.LastSuccessfulAt
		return &pinOutput{Body: out}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/agent/pins/{id}/assets",
		Summary:     "Get Agent Pin Assets",
		Description: "Get a page of assets for a pinned widget. Frozen pins serve the stored snapshot; live pins replay their plan.",
		Tags:        []string{"agent"},
		Guards:      guards,
		Problems:    []httpx.Problem{unauthorized, pinNotFound},
	}, func(ctx context.Context, input *pinAssetsInput) (*assetsPageOutput, error) {
		user, err := httpx.RequirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		userID := int32(user.UserID)
		pinID, err := uuid.Parse(input.ID)
		if err != nil {
			return nil, notFound(ctx, err)
		}
		_, ids, err := deps.Pins.AssetIDs(ctx, userID, pinID)
		if err != nil {
			return nil, notFound(ctx, err)
		}
		limit, offset := input.Page.clamp()
		var page []uuid.UUID
		if offset < len(ids) {
			page = ids[offset:min(offset+limit, len(ids))]
		}
		assets, err := snapshotAssets(ctx, deps, userID, page)
		if err != nil {
			return nil, notFound(ctx, err)
		}
		return &assetsPageOutput{Body: AgentRefAssetsDTO{
			Assets:     assets,
			Total:      len(ids),
			Pagination: assetquery.PaginationDTO{Limit: limit, Offset: offset},
		}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/agent/pins/{id}/assets/list",
		Summary:     "Query Agent Pin Assets",
		Description: "Query a pinned widget with the same list/filter/sort semantics as the assets gallery. Snapshot-order hydration remains available through GET /agent/pins/{id}/assets. A limit outside 1–100 is 20 and a negative offset 0.",
		Tags:        []string{"agent"},
		Guards:      guards,
		Success:     "Pin assets queried successfully",
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "Invalid request parameters"},
			unauthorized, pinNotFound,
			{Status: http.StatusServiceUnavailable, Description: "Image Semantic Analysis unavailable"},
			internal,
		},
		// The handler clamps the pagination and validates the rest itself.
		SkipValidateBody: true,
	}, func(ctx context.Context, input *pinQueryInput) (*pinQueryOutput, error) {
		if deps.Assets == nil {
			return nil, errors.New("asset service unavailable")
		}
		request := input.Body
		source, err := pinSource(ctx, deps, input.ID)
		if err != nil {
			return nil, err
		}
		assetquery.NormalizePagination(&request.Pagination)
		if err := assetquery.ValidateSearchType(request.SearchType); err != nil {
			return nil, badRequest(ctx, err)
		}
		if err := assetquery.ValidateSortBy(request.SortBy); err != nil {
			return nil, badRequest(ctx, err)
		}
		if err := assetquery.ValidateStackMode(request.StackMode); err != nil {
			return nil, badRequest(ctx, err)
		}
		if request.SearchType == "" {
			request.SearchType = "filename"
		}
		params, err := assetquery.Build(request.Query, request.SearchType, request.SortBy, request.ViewerTimezone, request.StackMode, request.Filter, request.Pagination)
		if err != nil {
			return nil, badRequest(ctx, err)
		}
		params = ownerScoped(ctx, params)
		params.Source = source

		result, err := deps.Assets.QueryBrowseItems(ctx, params)
		if err != nil {
			switch {
			case errors.Is(err, assets.ErrInvalidBrowseFilter):
				return nil, badRequest(ctx, err)
			case errors.Is(err, indexing.ErrSemanticSearchUnavailable):
				return nil, httpx.Fail(ctx, problem.About(http.StatusServiceUnavailable, err))
			}
			log.Printf("Failed to query pin assets: %v", err)
			return nil, err
		}
		return &pinQueryOutput{Body: assetquery.BrowseResponse(result, request.Pagination.Limit, request.Pagination.Offset)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/agent/pins/{id}/assets/search",
		Summary:     "Search Agent Pin Assets",
		Description: "Search a pinned widget with optional top results enhancement and filename fallback, constrained to the pin's asset set. A limit outside 1–100 is 20 and a negative offset 0.",
		Tags:        []string{"agent"},
		Guards:      guards,
		Success:     "Pin assets searched successfully",
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "Invalid request parameters"},
			unauthorized, pinNotFound, internal,
		},
		// The handler clamps the pagination and validates the rest itself.
		SkipValidateBody: true,
	}, func(ctx context.Context, input *pinSearchInput) (*pinSearchOutput, error) {
		if deps.Assets == nil {
			return nil, errors.New("asset service unavailable")
		}
		request := input.Body
		source, err := pinSource(ctx, deps, input.ID)
		if err != nil {
			return nil, err
		}
		assetquery.NormalizePagination(&request.Pagination)
		if err := assetquery.ValidateSortBy(request.SortBy); err != nil {
			return nil, badRequest(ctx, err)
		}
		if err := assetquery.RejectSearchStackMode(request.StackMode); err != nil {
			return nil, badRequest(ctx, err)
		}
		if err := assetquery.ValidateEnhancementMode(request.EnhancementMode); err != nil {
			return nil, badRequest(ctx, err)
		}
		if request.EnhancementMode == "" {
			request.EnhancementMode = string(assets.SearchEnhancementModeAuto)
		}
		if request.SimilarToAssetID != nil && strings.TrimSpace(*request.SimilarToAssetID) != "" {
			return nil, badRequest(ctx, errors.New("similar_to_asset_id is not supported for pin search"))
		}
		params, err := assetquery.Build(request.Query, "filename", request.SortBy, request.ViewerTimezone, "", request.Filter, request.Pagination)
		if err != nil {
			return nil, badRequest(ctx, err)
		}
		params = ownerScoped(ctx, params)
		params.Source = source

		result, err := deps.Assets.SearchBrowseItems(ctx, assets.SearchAssetsParams{
			QueryAssetsParams: params,
			EnhancementMode:   assets.SearchEnhancementMode(request.EnhancementMode),
			TopResultsLimit:   request.TopResultsLimit,
			Debug:             request.Debug,
		})
		if err != nil {
			if errors.Is(err, assets.ErrInvalidBrowseFilter) {
				return nil, badRequest(ctx, err)
			}
			log.Printf("Failed to search pin assets: %v", err)
			return nil, err
		}
		return &pinSearchOutput{Body: assetquery.SearchResponse(result, request.Pagination.Limit, request.Pagination.Offset)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPatch,
		Path:        "/api/v1/agent/pins/{id}",
		Summary:     "Update Agent Pin",
		Description: "Patch one pinned widget. Send title to rename it, widget to switch which view it renders through; both are optional.",
		Tags:        []string{"agent"},
		Guards:      guards,
		Problems:    []httpx.Problem{invalid, unauthorized, pinNotFound},
	}, func(ctx context.Context, input *updatePinInput) (*successOutput, error) {
		user, err := httpx.RequirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		userID := int32(user.UserID)
		pinID, err := uuid.Parse(input.ID)
		if err != nil {
			return nil, notFound(ctx, err)
		}
		if input.Body.Title != nil {
			if err := deps.Pins.UpdateTitle(ctx, userID, pinID, *input.Body.Title); err != nil {
				return nil, err
			}
		}
		if input.Body.Widget != nil {
			err := deps.Pins.UpdateWidget(ctx, userID, pinID, *input.Body.Widget)
			if errors.Is(err, pins.ErrUnknownWidget) {
				return nil, badRequest(ctx, err)
			}
			if err != nil {
				return nil, err
			}
		}
		return &successOutput{Body: httpx.SuccessResponse{Message: "Pin updated"}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodDelete,
		Path:        "/api/v1/agent/pins/{id}",
		Summary:     "Delete Agent Pin",
		Description: "Remove a pinned widget from the board.",
		Tags:        []string{"agent"},
		Guards:      guards,
		Problems:    []httpx.Problem{unauthorized, pinNotFound},
	}, func(ctx context.Context, input *pinInput) (*successOutput, error) {
		user, err := httpx.RequirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		pinID, err := uuid.Parse(input.ID)
		if err != nil {
			return nil, notFound(ctx, err)
		}
		if err := deps.Pins.Delete(ctx, int32(user.UserID), pinID); err != nil {
			return nil, err
		}
		return &successOutput{Body: httpx.SuccessResponse{Message: "Pin deleted"}}, nil
	})
}

// pinSource is the signed-in user's pin as a browse source that keeps its
// snapshot order; another user's pin, or none, is a 404.
func pinSource(ctx context.Context, deps Deps, rawID string) (*assets.AssetSetSource, error) {
	user, err := httpx.RequirePrincipal(ctx)
	if err != nil {
		return nil, err
	}
	pinID, err := uuid.Parse(rawID)
	if err != nil {
		return nil, notFound(ctx, err)
	}
	_, ids, err := deps.Pins.AssetIDs(ctx, int32(user.UserID), pinID)
	if err != nil {
		return nil, notFound(ctx, err)
	}
	return &assets.AssetSetSource{
		Kind:                  assets.AssetSetSourcePin,
		AssetIDs:              ids,
		PreserveSnapshotOrder: true,
	}, nil
}

// ownerScoped limits a pin browse to the signed-in user's Assets, as the
// asset wall does.
func ownerScoped(ctx context.Context, params assets.QueryAssetsParams) assets.QueryAssetsParams {
	user, _ := httpx.Principal(ctx)
	return assetquery.ScopeToOwner(params, user)
}

func toAgentPinDTO(pin repo.AgentPin) AgentPinDTO {
	return AgentPinDTO{
		PinID:     pin.PinID.String(),
		Title:     pin.Title,
		Widget:    pin.Widget,
		Mode:      pin.Mode,
		Count:     len(pin.AssetIds),
		Summary:   pin.Summary,
		Truncated: pin.Truncated,
		Layout: AgentPinLayoutDTO{
			X: int(pin.LayoutX), Y: int(pin.LayoutY), W: int(pin.LayoutW), H: int(pin.LayoutH),
		},
		CreatedAt:               pin.CreatedAt.Time,
		LastSuccessfulRefreshAt: timePointer(pin.LastSuccessfulRefreshAt),
	}
}

func timePointer(value dbtypes.Timestamp) *time.Time {
	if !value.Valid {
		return nil
	}
	t := value.Time
	return &t
}
