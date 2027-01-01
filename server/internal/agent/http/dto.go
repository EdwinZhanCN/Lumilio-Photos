package http

import (
	"encoding/json"
	"time"

	"lumilio.dev/server/internal/agent"
	agentcompose "lumilio.dev/server/internal/agent/compose"
	"lumilio.dev/server/internal/agent/ops"
	agentstore "lumilio.dev/server/internal/agent/store"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/dto"
	"lumilio.dev/server/internal/kernel/owner"
)

// The request and response bodies of the agent operations, as the old
// server declared them (legacy: server/internal/api/agent/types.go).

// AgentChatRequest is the contract's AgentChatRequest.
type AgentChatRequest struct {
	ThreadID string        `json:"thread_id,omitempty"`
	Query    string        `json:"query" minLength:"1"`
	Mode     string        `json:"mode" enum:"free,review,organize,analyze,curate"`
	Context  []ContextItem `json:"context,omitempty"`
	Mentions []MentionItem `json:"mentions,omitempty"`
}

// ContextItem is the contract's ContextItem.
type ContextItem struct {
	Type     string   `json:"type,omitempty"`
	AssetIDs []string `json:"asset_ids,omitempty"`
	Label    string   `json:"label,omitempty"`
}

// MentionItem is the contract's MentionItem.
type MentionItem struct {
	Type  string `json:"type,omitempty"`
	ID    string `json:"id,omitempty"`
	Label string `json:"label,omitempty"`
}

// AgentCancelRequest is the contract's AgentCancelRequest.
type AgentCancelRequest struct {
	ThreadID string `json:"thread_id" minLength:"1"`
	RunID    string `json:"run_id" minLength:"1" format:"uuid"`
}

// AgentCancelResponse is the contract's AgentCancelResponse.
type AgentCancelResponse struct {
	ThreadID string `json:"thread_id"`
	RunID    string `json:"run_id"`
	Status   string `json:"status" enum:"cancel_requested,cancelled,completed,failed"`
}

// AgentEffectStatusResponse is the contract's AgentEffectStatusResponse.
type AgentEffectStatusResponse struct {
	EffectID string         `json:"effect_id"`
	Status   string         `json:"status" enum:"pending,committed,rejected,cancelled,failed"`
	Receipt  *EffectReceipt `json:"receipt,omitempty"`
}

// EffectReceipt is the contract's EffectReceipt.
type EffectReceipt struct {
	EffectID         string `json:"effect_id"`
	ToolName         string `json:"tool_name"`
	Status           string `json:"status"`
	Count            int    `json:"count"`
	PlaylistID       string `json:"playlist_id,omitempty"`
	AlbumID          int    `json:"album_id,omitempty"`
	Message          string `json:"message"`
	AlreadyCommitted bool   `json:"already_committed,omitempty"`
}

// AgentResumeRequest is the contract's AgentResumeRequest.
type AgentResumeRequest struct {
	ThreadID string         `json:"thread_id" minLength:"1"`
	Targets  map[string]any `json:"targets"`
}

// ToolInfoResponse is the contract's ToolInfoResponse.
type ToolInfoResponse struct {
	Name  string         `json:"name"`
	Desc  string         `json:"desc"`
	Extra map[string]any `json:"extra,omitempty"`
}

// AgentMusicRefDTO is the contract's AgentMusicRefDTO.
type AgentMusicRefDTO struct {
	Tracks    httpapi.List[dto.MusicTrackDTO] `json:"tracks"`
	Total     int                             `json:"total"`
	Truncated bool                            `json:"truncated"`
}

// AgentRefDTO is the contract's AgentRefDTO.
type AgentRefDTO struct {
	RefID     string             `json:"ref_id" example:"r3_kyoto"`
	Count     int                `json:"count" example:"97"`
	Truncated bool               `json:"truncated,omitempty"`
	Op        string             `json:"op,omitempty" example:"combine"`
	CreatedAt time.Time          `json:"created_at"`
	Facets    *AgentRefFacetsDTO `json:"facets,omitempty"`
}

// AgentRefFacetsDTO is the contract's AgentRefFacetsDTO.
type AgentRefFacetsDTO struct {
	Count                int                   `json:"count"`
	DateRange            *AgentDateRangeDTO    `json:"date_range,omitempty"`
	Histogram            []AgentFacetBucket    `json:"histogram,omitempty"`
	HistogramGranularity string                `json:"histogram_granularity,omitempty" example:"day" enum:"hour,day,month,year"`
	Types                map[string]int        `json:"types,omitempty"`
	TopPlaces            []AgentNameCountDTO   `json:"top_places,omitempty"`
	TopPeople            []AgentNameCountDTO   `json:"top_people,omitempty"`
	Cameras              []AgentNameCountDTO   `json:"cameras,omitempty"`
	FocalLengths         []AgentNameCountDTO   `json:"focal_lengths,omitempty"`
	Lenses               []AgentNameCountDTO   `json:"lenses,omitempty"`
	LikedCount           int                   `json:"liked_count,omitempty"`
	RatingDist           []int                 `json:"rating_dist,omitempty"`
	Quality              *AgentQualityStatsDTO `json:"quality,omitempty"`
}

// AgentQualityStatsDTO is the contract's AgentQualityStatsDTO.
type AgentQualityStatsDTO struct {
	Scored   int     `json:"scored" example:"318"`
	Unscored int     `json:"unscored" example:"2"`
	P25      float64 `json:"p25" example:"5.1"`
	P50      float64 `json:"p50" example:"5.7"`
	P75      float64 `json:"p75" example:"6.3"`
	P90      float64 `json:"p90" example:"7"`
}

// AgentDateRangeDTO is the contract's AgentDateRangeDTO.
type AgentDateRangeDTO struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

// AgentFacetBucket is the contract's AgentFacetBucket.
type AgentFacetBucket struct {
	Bucket string `json:"bucket" example:"2025-04"`
	Count  int    `json:"count" example:"12"`
}

// AgentNameCountDTO is the contract's AgentNameCountDTO.
type AgentNameCountDTO struct {
	Name  string `json:"name" example:"Kyoto"`
	Count int    `json:"count" example:"42"`
}

// AgentRefAssetsDTO is the contract's AgentRefAssetsDTO.
type AgentRefAssetsDTO struct {
	Assets     httpapi.List[dto.AssetDTO] `json:"assets"`
	Total      int                        `json:"total" example:"97"`
	Pagination dto.PaginationDTO          `json:"pagination"`
}

// AgentPinLayoutDTO is the contract's AgentPinLayoutDTO.
type AgentPinLayoutDTO struct {
	X int `json:"x" required:"false" example:"0"`
	Y int `json:"y" required:"false" example:"0"`
	W int `json:"w" required:"false" example:"4"`
	H int `json:"h" required:"false" example:"4"`
}

// AgentPinDTO is the contract's AgentPinDTO.
type AgentPinDTO struct {
	PinID                   string             `json:"pin_id" example:"7d4df41e-9aa2-4d44-9a3d-111111111111"`
	Title                   string             `json:"title" example:"Kyoto 2025"`
	Widget                  string             `json:"widget" example:"cover_card"`
	Mode                    string             `json:"mode" example:"frozen" enum:"frozen,live"`
	Count                   int                `json:"count" example:"24"`
	Summary                 string             `json:"summary,omitempty"`
	Truncated               bool               `json:"truncated,omitempty"`
	Layout                  AgentPinLayoutDTO  `json:"layout"`
	Facets                  *AgentRefFacetsDTO `json:"facets,omitempty"`
	CreatedAt               time.Time          `json:"created_at"`
	HydrationSource         string             `json:"hydration_source,omitempty" enum:"live_replay,frozen_snapshot,frozen_fallback"`
	FallbackReason          string             `json:"fallback_reason,omitempty"`
	LastSuccessfulRefreshAt *time.Time         `json:"last_successful_refresh_at,omitempty"`
}

// CreateAgentPinRequest is the contract's CreateAgentPinRequest.
type CreateAgentPinRequest struct {
	RefID    string             `json:"ref_id" minLength:"1"`
	ThreadID string             `json:"thread_id" minLength:"1"`
	Title    string             `json:"title,omitempty"`
	Widget   string             `json:"widget,omitempty" example:"cover_card"`
	Mode     string             `json:"mode,omitempty" enum:"frozen,live"`
	Layout   *AgentPinLayoutDTO `json:"layout,omitempty"`
}

// UpdateAgentPinLayoutRequest is the contract's UpdateAgentPinLayoutRequest.
type UpdateAgentPinLayoutRequest struct {
	Layouts []AgentPinLayoutItemDTO `json:"layouts"`
}

// UpdateAgentPinRequest is the contract's UpdateAgentPinRequest.
type UpdateAgentPinRequest struct {
	Title  *string `json:"title,omitempty" example:"Kyoto 2025"`
	Widget *string `json:"widget,omitempty" example:"number_card"`
}

// AgentPinLayoutItemDTO is the contract's AgentPinLayoutItemDTO.
type AgentPinLayoutItemDTO struct {
	PinID string `json:"pin_id" minLength:"1"`
	X     int    `json:"x" required:"false"`
	Y     int    `json:"y" required:"false"`
	W     int    `json:"w" required:"false"`
	H     int    `json:"h" required:"false"`
}

// ProblemReferenceDTO is the error event's data: the retryable
// agent/operation-failed reference the web localizes.
type ProblemReferenceDTO struct {
	Type      string `json:"type"`
	Instance  string `json:"instance"`
	Retryable bool   `json:"retryable"`
}

// ---- conversions ----

func facetsDTO(f ops.Facets) *AgentRefFacetsDTO {
	out := &AgentRefFacetsDTO{Count: f.Count, HistogramGranularity: f.HistogramGranularity, Types: f.Types,
		LikedCount: f.LikedCount, RatingDist: f.RatingDist}
	if f.DateRange != nil {
		out.DateRange = &AgentDateRangeDTO{From: f.DateRange.From, To: f.DateRange.To}
	}
	for _, b := range f.Histogram {
		out.Histogram = append(out.Histogram, AgentFacetBucket(b))
	}
	names := func(in []ops.NameCount) []AgentNameCountDTO {
		var o []AgentNameCountDTO
		for _, n := range in {
			o = append(o, AgentNameCountDTO(n))
		}
		return o
	}
	out.TopPlaces, out.TopPeople = names(f.TopPlaces), names(f.TopPeople)
	out.Cameras, out.FocalLengths, out.Lenses = names(f.Cameras), names(f.FocalLengths), names(f.Lenses)
	if q := f.Quality; q != nil {
		out.Quality = &AgentQualityStatsDTO{Scored: q.Scored, Unscored: q.Unscored, P25: q.P25, P50: q.P50, P75: q.P75, P90: q.P90}
	}
	return out
}

func pinDTO(p agentstore.Pin) AgentPinDTO {
	out := AgentPinDTO{PinID: p.ID.String(), Title: p.Title, Widget: p.Widget, Mode: string(p.Mode), Count: len(p.AssetIDs),
		Summary: p.Summary, Truncated: p.Truncated, CreatedAt: p.CreatedAt,
		Layout: AgentPinLayoutDTO{X: p.Layout.X, Y: p.Layout.Y, W: p.Layout.W, H: p.Layout.H}}
	if !p.LastRefresh.IsZero() {
		t := p.LastRefresh
		out.LastSuccessfulRefreshAt = &t
	}
	return out
}

func receiptDTO(r agent.EffectReceipt) *EffectReceipt {
	v := EffectReceipt(r)
	return &v
}

// assetDTO is the asset wall's AssetDTO of a row (legacy: refs.go:184-186
// renders the agent's Asset as the wall does; browse/http assetDTO).
func assetDTO(a assetstore.Asset) dto.AssetDTO {
	ownerID := int32(a.Owner)
	d := dto.AssetDTO{
		AssetID: a.ID.String(), OwnerID: &ownerID, ContentID: a.ContentID.String(), Type: string(a.Type),
		OriginalFilename: a.OriginalFilename, MimeType: a.MimeType, Width: narrow32(a.Width), Height: narrow32(a.Height), Duration: a.Duration,
		UploadTime: a.UploadTime.UTC(), GPSLatitude: a.GPSLatitude, GPSLongitude: a.GPSLongitude, Rating: narrow32(a.Rating),
		LifecycleState: string(a.Lifecycle), Status: dto.AssetStatusDTO{State: statusState(a.Status)},
		Colors: dto.ColorsOf(a.Colors),
	}
	if a.TakenTime != nil {
		t := a.TakenTime.UTC()
		d.TakenTime = &t
	}
	if a.CaptureOffsetMinutes != nil {
		v := int16(*a.CaptureOffsetMinutes)
		d.CaptureOffsetMinutes = &v
	}
	liked := a.Liked
	d.Liked = &liked
	if a.SpecificMetadata != "" {
		d.Metadata = json.RawMessage(a.SpecificMetadata)
	}
	return d
}

func narrow32(v *int64) *int32 {
	if v == nil {
		return nil
	}
	n := int32(*v)
	return &n
}

const (
	stateProcessing = "processing"
	stateCompleted  = "completed"
	stateFailed     = "failed"
)

func statusState(raw string) string {
	var stored struct {
		State string `json:"state"`
	}
	if raw == "" || json.Unmarshal([]byte(raw), &stored) != nil {
		return stateProcessing
	}
	switch stored.State {
	case stateCompleted, stateFailed, stateProcessing:
		return stored.State
	}
	return stateProcessing
}

func pageDTO(p ops.Page) AgentRefAssetsDTO {
	assets := make(httpapi.List[dto.AssetDTO], 0, len(p.Assets))
	for _, a := range p.Assets {
		assets = append(assets, assetDTO(a))
	}
	return AgentRefAssetsDTO{Assets: assets, Total: p.Total, Pagination: dto.PaginationDTO{Limit: p.Limit, Offset: p.Offset}}
}

// trackDTO is the ref's track with only the fields the old route filled
// (legacy: refs.go:139-147).
// trackDTO is the old ref track (legacy: api/agent/refs.go:141-146): the
// caller as owner, the selection's columns, the rest of the track left out.
func trackDTO(t agentcompose.MusicTrack, user owner.UserID) dto.MusicTrackDTO {
	return dto.MusicTrackDTO{TrackID: t.ID.String(), OwnerID: int32(user), Title: t.Title, ArtistName: t.ArtistName,
		AlbumTitle: t.AlbumTitle, Genre: t.Genre, Duration: t.Duration, Rating: t.Rating, Liked: t.Liked,
		OriginalFilename: t.OriginalFilename, MimeType: t.MimeType}
}
