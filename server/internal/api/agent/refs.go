package agent

import (
	"context"
	"errors"
	"net/http"

	"server/internal/agent/core"
	"server/internal/agent/ref"
	"server/internal/api/assetquery"
	"server/internal/api/httpx"
	musicapi "server/internal/api/music"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// Paging of ref and pin hydration: a limit that is not positive is the
// default and one above the maximum is the maximum; a negative offset is 0.
const (
	refAssetsDefaultLimit = 50
	refAssetsMaxLimit     = 200
)

var errRefNotFound = errors.New("ref not found")

type refInput struct {
	ID string `path:"id" doc:"Ref ID"`
	// ThreadID is not required by the schema: a missing thread is the same
	// 404 as any other ref that cannot be reached.
	ThreadID string `query:"thread_id" doc:"Thread (conversation) the ref belongs to"`
}

type refOutput struct{ Body AgentRefDTO }

// Page is one hydration page request.
type Page struct {
	Limit  int `query:"limit" default:"50" doc:"Page size (default 50, max 200)"`
	Offset int `query:"offset" default:"0" doc:"Page offset (default 0)"`
}

// clamp is the page actually served.
func (p Page) clamp() (limit, offset int) {
	limit, offset = refAssetsDefaultLimit, 0
	if p.Limit > 0 {
		limit = min(p.Limit, refAssetsMaxLimit)
	}
	if p.Offset >= 0 {
		offset = p.Offset
	}
	return limit, offset
}

type refAssetsInput struct {
	ID       string `path:"id" doc:"Ref ID"`
	ThreadID string `query:"thread_id" doc:"Thread (conversation) the ref belongs to"`
	Page
}

type assetsPageOutput struct{ Body AgentRefAssetsDTO }

type refMusicInput struct {
	ID       string `path:"id" doc:"Ref ID"`
	ThreadID string `query:"thread_id" doc:"Thread ID"`
}

type musicOutput struct{ Body AgentMusicRefDTO }

func registerRefs(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/agent/refs/{id}",
		Summary:     "Get Agent Ref Metadata",
		Description: "Get metadata and facet summary for an agent ref. Refs are scoped to the requesting user and thread.",
		Tags:        []string{"agent"},
		Guards:      guards,
		Problems:    []httpx.Problem{unauthorized, {Status: http.StatusNotFound, Description: "Ref not found"}},
	}, func(ctx context.Context, input *refInput) (*refOutput, error) {
		r, err := resolveRef(ctx, deps, input.ID, input.ThreadID)
		if err != nil {
			return nil, err
		}
		facetSummary, err := deps.Libraries.ForUser(r.Scope.UserID).BuildFacets(ctx, r)
		if err != nil {
			return nil, err
		}
		return &refOutput{Body: AgentRefDTO{
			RefID:     r.ID,
			Count:     r.Count(),
			Truncated: r.Truncated,
			Op:        r.Plan.Op,
			CreatedAt: r.CreatedAt,
			Facets:    ToAgentRefFacetsDTO(facetSummary),
		}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/agent/refs/{id}/assets",
		Summary:     "Get Agent Ref Assets",
		Description: "Get a page of assets for an agent ref, in snapshot order.",
		Tags:        []string{"agent"},
		Guards:      guards,
		Problems:    []httpx.Problem{unauthorized, {Status: http.StatusNotFound, Description: "Ref not found"}},
	}, func(ctx context.Context, input *refAssetsInput) (*assetsPageOutput, error) {
		r, err := resolveRef(ctx, deps, input.ID, input.ThreadID)
		if err != nil {
			return nil, err
		}
		limit, offset := input.Page.clamp()
		page := r.Slice(offset, limit)
		assets, err := snapshotAssets(ctx, deps, r.Scope.UserID, page)
		if err != nil {
			return nil, notFound(ctx, errRefNotFound)
		}
		return &assetsPageOutput{Body: AgentRefAssetsDTO{
			Assets:     assets,
			Total:      r.Count(),
			Pagination: assetquery.PaginationDTO{Limit: limit, Offset: offset},
		}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:   http.MethodGet,
		Path:     "/api/v1/agent/refs/{id}/music",
		Summary:  "Hydrate music selection",
		Tags:     []string{"agent"},
		Guards:   guards,
		Problems: []httpx.Problem{documented(http.StatusNotFound)},
	}, func(ctx context.Context, input *refMusicInput) (*musicOutput, error) {
		r, err := resolveRef(ctx, deps, input.ID, input.ThreadID)
		if err != nil {
			return nil, err
		}
		rows, err := deps.Libraries.ForUser(r.Scope.UserID).MusicTracks(ctx, r.AssetIDs)
		if err != nil {
			return nil, notFound(ctx, errRefNotFound)
		}
		tracks := make([]musicapi.MusicTrackDTO, 0, len(rows))
		for _, row := range rows {
			tracks = append(tracks, musicapi.MusicTrackDTO{
				TrackID: row.TrackID.String(), OwnerID: r.Scope.UserID, Title: row.Title,
				ArtistName: row.ArtistName, AlbumTitle: row.AlbumTitle, Genre: row.Genre,
				Duration: row.Duration, Rating: row.Rating, Liked: row.Liked,
				OriginalFilename: row.OriginalFilename, MimeType: row.MimeType,
			})
		}
		return &musicOutput{Body: AgentMusicRefDTO{Tracks: tracks, Total: r.Count(), Truncated: r.Truncated}}, nil
	})
}

// resolveRef dereferences a ref within the signed-in user's thread scope.
// A missing thread or ref, and one in another scope, are all 404:
// existence never leaks (INV-4).
func resolveRef(ctx context.Context, deps Deps, refID, threadID string) (*ref.Ref, error) {
	user, err := httpx.RequirePrincipal(ctx)
	if err != nil {
		return nil, err
	}
	if threadID == "" || refID == "" {
		return nil, notFound(ctx, errRefNotFound)
	}
	// Get answers a *ref.Error, which must not become a non-nil error.
	r, refErr := deps.Refs.Get(ctx, ref.Scope{UserID: int32(user.UserID), ThreadID: threadID}, refID)
	if refErr != nil {
		return nil, notFound(ctx, errRefNotFound)
	}
	return r, nil
}

// snapshotAssets reads page's Assets the user may see, in page order: the
// library read has no order guarantee.
func snapshotAssets(ctx context.Context, deps Deps, userID int32, page []uuid.UUID) ([]assetquery.AssetDTO, error) {
	assets := make([]assetquery.AssetDTO, 0, len(page))
	if len(page) == 0 {
		return assets, nil
	}
	rows, err := deps.Libraries.ForUser(userID).Assets(ctx, page)
	if err != nil {
		return nil, err
	}
	byID := make(map[uuid.UUID]assetquery.AssetDTO, len(rows))
	for _, row := range rows {
		byID[row.AssetID] = toAssetDTO(row)
	}
	for _, id := range page {
		if row, found := byID[id]; found {
			assets = append(assets, row)
		}
	}
	return assets, nil
}

// toAssetDTO maps a ref or pin page's Asset to the wire shape the asset
// wall uses, field for field as [assetquery.ToAssetDTO] maps an Asset row.
func toAssetDTO(a core.Asset) assetquery.AssetDTO {
	var width *int32
	if a.Width != nil {
		value := int32(*a.Width)
		width = &value
	}
	var height *int32
	if a.Height != nil {
		value := int32(*a.Height)
		height = &value
	}
	var captureOffsetMinutes *int16
	if a.CaptureOffsetMinutes != nil {
		value := int16(*a.CaptureOffsetMinutes)
		captureOffsetMinutes = &value
	}
	var rating *int32
	if a.Rating != nil {
		value := int32(*a.Rating)
		rating = &value
	}
	liked := a.Liked
	return assetquery.AssetDTO{
		AssetID:              a.AssetID.String(),
		OwnerID:              a.OwnerID,
		ContentID:            a.ContentID.String(),
		Type:                 a.Type,
		OriginalFilename:     a.OriginalFilename,
		MimeType:             a.MimeType,
		Width:                width,
		Height:               height,
		Duration:             a.Duration,
		UploadTime:           a.UploadTime,
		TakenTime:            a.TakenTime,
		CaptureOffsetMinutes: captureOffsetMinutes,
		GPSLatitude:          a.GPSLatitude,
		GPSLongitude:         a.GPSLongitude,
		Rating:               rating,
		Liked:                &liked,
		LifecycleState:       a.LifecycleState,
		Metadata:             a.SpecificMetadata,
		Status:               assetquery.ToAssetStatusDTO(a.Status),
	}
}
