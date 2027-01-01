package http

import (
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/dto"
)

// The DTOs of the event routes, as the old server declared them (legacy:
// server/internal/api/events/types.go, events.go:39-118; relations.go:13-25).

// EventSummaryDTO is one Event as the routes answer it.
type EventSummaryDTO struct {
	EventID          string  `json:"event_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	RedirectedFrom   string  `json:"redirected_from,omitempty"`
	StartAt          int64   `json:"start_at"`
	EndAt            int64   `json:"end_at"`
	Timezone         *string `json:"timezone,omitempty"`
	TitleOverride    *string `json:"title_override,omitempty"`
	CoverMediaItemID *string `json:"cover_media_item_id,omitempty"`
	CoverAssetID     *string `json:"cover_asset_id,omitempty"`
	IsHidden         bool    `json:"is_hidden"`
	MediaCount       int     `json:"media_count"`
	DisplayableCount int     `json:"displayable_count"`
	CanonicalCount   int     `json:"canonical_media_count"`
	ProjectedCount   int     `json:"projected_media_count"`
	// FrameAssetIDs are the assets of the Event's contact sheet: the cover,
	// then up to three of different moments of it, in capture order.
	FrameAssetIDs httpapi.List[string] `json:"frame_asset_ids"`
	// PlaceNames are up to three places the Event was photographed at, the
	// most photographed first; empty while no place of it has a name.
	PlaceNames httpapi.List[string] `json:"place_names"`
}

// EventDetailDTO is GET /events/{id}.
type EventDetailDTO struct {
	EventSummaryDTO
	AlgorithmVersion string `json:"algorithm_version"`
	PendingRebuild   bool   `json:"pending_rebuild"`
}

// EventListPageDTO is one page of GET /events.
type EventListPageDTO struct {
	Events     httpapi.List[EventSummaryDTO] `json:"events"`
	NextCursor string                        `json:"next_cursor,omitempty"`
	// Total is how many Events the whole list has, over all its pages.
	Total int64 `json:"total" example:"84"`
}

// EventAssetDTO is one entry of GET /events/{id}/assets.
type EventAssetDTO struct {
	Position    int64  `json:"position"`
	MediaItemID string `json:"media_item_id"`
	AssetID     string `json:"asset_id"`
}

// EventAssetsPageDTO is GET /events/{id}/assets; omitted_members is every
// entry, listed or not (oddity 2), and next_cursor is never set.
type EventAssetsPageDTO struct {
	Assets         httpapi.List[EventAssetDTO] `json:"assets"`
	OmittedMembers int                         `json:"omitted_members"`
	NextCursor     string                      `json:"next_cursor,omitempty"`
}

// EventRoutePointDTO is a position on an Event's route.
type EventRoutePointDTO struct {
	Latitude  float64 `json:"latitude" example:"46.6242"`
	Longitude float64 `json:"longitude" example:"8.0414"`
}

// EventRouteDTO is GET /events/{id}/route: where the Event was photographed, in
// capture order, a stay in one spot counted once.
type EventRouteDTO struct {
	Points httpapi.List[EventRoutePointDTO] `json:"points"`
}

// EventPatchRequestDTO changes an Event's presentation state; every field
// may be absent. Setting and clearing one override together is a 400.
type EventPatchRequestDTO struct {
	TitleOverride      *string `json:"title_override" required:"false"`
	ClearTitleOverride bool    `json:"clear_title_override" required:"false"`
	CoverMediaItemID   *string `json:"cover_media_item_id" required:"false"`
	ClearCoverOverride bool    `json:"clear_cover_override" required:"false"`
	IsHidden           *bool   `json:"is_hidden" required:"false"`
}

// EventMutationResponseDTO is the answer of a correction.
type EventMutationResponseDTO struct {
	Event          EventSummaryDTO `json:"event"`
	PendingRebuild bool            `json:"pending_rebuild"`
}

// EventRebuildRequestDTO selects whose Events to rebuild: the caller's
// own when owner_id is absent; another owner's only for an administrator.
type EventRebuildRequestDTO struct {
	OwnerID *int32 `json:"owner_id" required:"false"`
}

// EventRebuildAcceptedDTO is the answer of POST /events/rebuild.
type EventRebuildAcceptedDTO struct {
	RunID             string `json:"run_id"`
	OwnerID           int32  `json:"owner_id"`
	RequestedRevision int64  `json:"requested_revision"`
}

// EventRebuildStatusDTO is an owner's rebuild status.
type EventRebuildStatusDTO struct {
	Initialized       bool   `json:"initialized"`
	AlgorithmVersion  string `json:"algorithm_version"`
	Paused            bool   `json:"paused"`
	Revision          int64  `json:"revision"`
	SourceRevision    int64  `json:"source_revision"`
	PublishedRevision int64  `json:"published_revision"`
	PendingRanges     int    `json:"pending_ranges"`
	Pending           bool   `json:"pending"`
	QueuedRunID       string `json:"queued_run_id,omitempty"`
	RunningRunID      string `json:"running_run_id,omitempty"`
	LastSuccessRunID  string `json:"last_success_run_id,omitempty"`
	LastFailureRunID  string `json:"last_failure_run_id,omitempty"`
	LastErrorCode     string `json:"last_error_code,omitempty"`
}

// EventRebuildStateRequestDTO pauses or resumes automatic rebuilds; an
// absent paused resumes them.
type EventRebuildStateRequestDTO struct {
	Paused  bool   `json:"paused" required:"false"`
	OwnerID *int32 `json:"owner_id" required:"false"`
}

// EventShareRequestDTO is the body of POST /events/{id}/share.
type EventShareRequestDTO struct {
	Title            string  `json:"title" minLength:"1"`
	Description      *string `json:"description,omitempty"`
	ExpiresInDays    int     `json:"expires_in_days,omitempty"`
	AllowDownload    bool    `json:"allow_download,omitempty"`
	IncludeOriginals bool    `json:"include_originals,omitempty"`
	Password         string  `json:"password,omitempty" minLength:"4" maxLength:"72" doc:"Asked of whoever opens the link; omitted for none. At most 72 bytes."`
}

// ResourceRef is one end of a relation.
type ResourceRef struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// ResourceRelation is one typed relation.
type ResourceRelation struct {
	From       ResourceRef    `json:"from"`
	Relation   string         `json:"relation"`
	To         ResourceRef    `json:"to"`
	Origin     string         `json:"origin"`
	Confidence *float32       `json:"confidence,omitempty"`
	Facts      map[string]any `json:"facts"`
}

// EventRelationsResponseDTO is the answer of the relation reads.
type EventRelationsResponseDTO struct {
	Relations     httpapi.List[ResourceRelation] `json:"relations"`
	Complete      bool                           `json:"complete"`
	SourceVersion string                         `json:"source_version"`
}

// EventMergeRequestDTO is the body of POST /events/merge.
type EventMergeRequestDTO struct {
	EventIDs        []string `json:"event_ids" minItems:"2"`
	SurvivorEventID string   `json:"survivor_event_id" minLength:"1"`
}

// EventSplitRequestDTO is the body of POST /events/{id}/split.
type EventSplitRequestDTO struct {
	BeforeMediaItemID string `json:"before_media_item_id" minLength:"1"`
}

// EventAddMembersRequestDTO is the body of POST /events/{id}/members.
type EventAddMembersRequestDTO struct {
	AssetIDs []string `json:"asset_ids" minItems:"1"`
}

// ---- inputs and outputs ----

// ListInput is GET /events.
type ListInput struct {
	RepositoryID  string `query:"repository_id" doc:"Optional repository UUID filter"`
	IncludeHidden bool   `query:"include_hidden" default:"false" doc:"Include Events hidden from the default grid"`
	Limit         int    `query:"limit" default:"50" minimum:"1" maximum:"100" doc:"Page size"`
	Cursor        string `query:"cursor" doc:"Opaque cursor"`
}

// ListOutput is a page of Events.
type ListOutput struct{ Body EventListPageDTO }

// EventInput is GET /events/{id}.
type EventInput struct {
	ID           string `path:"id" doc:"Event UUID"`
	RepositoryID string `query:"repository_id" doc:"Optional repository Browse Scope"`
}

// DetailOutput is one Event.
type DetailOutput struct{ Body EventDetailDTO }

// AssetsInput is GET /events/{id}/assets.
type AssetsInput struct {
	ID           string `path:"id" doc:"Event UUID"`
	RepositoryID string `query:"repository_id" doc:"Optional repository Browse Scope"`
	Limit        int    `query:"limit" default:"100" minimum:"1" maximum:"500" doc:"Page size"`
}

// AssetsOutput is an Event's Assets.
type AssetsOutput struct{ Body EventAssetsPageDTO }

// PatchInput is PATCH /events/{id}.
type PatchInput struct {
	ID   string `path:"id" doc:"Event UUID"`
	Body EventPatchRequestDTO
}

// MutationOutput is the answer of a correction.
type MutationOutput struct{ Body EventMutationResponseDTO }

// RebuildInput is POST /events/rebuild.
type RebuildInput struct{ Body EventRebuildRequestDTO }

// RebuildOutput is an accepted rebuild.
type RebuildOutput struct{ Body EventRebuildAcceptedDTO }

// StatusOutput is a rebuild status.
type StatusOutput struct{ Body EventRebuildStatusDTO }

// RebuildStateInput is PATCH /events/rebuild/state.
type RebuildStateInput struct{ Body EventRebuildStateRequestDTO }

// ShareInput is POST /events/{id}/share.
type ShareInput struct {
	ID   string `path:"id" doc:"Event UUID"`
	Body EventShareRequestDTO
}

// ShareOutput is the created link with its token.
type ShareOutput struct {
	Body dto.CreateShareLinkResponseDTO
}

// RouteInput is GET /events/{id}/route.
type RouteInput struct {
	ID string `path:"id" doc:"Event UUID"`
}

// RouteOutput is an Event's route.
type RouteOutput struct{ Body EventRouteDTO }

// RelationsInput is GET /events/{id}/relations.
type RelationsInput struct {
	ID string `path:"id" doc:"Event UUID"`
}

// RelationsOutput is a list of relations.
type RelationsOutput struct{ Body EventRelationsResponseDTO }

// PersonInput is GET /people/{id}/events.
type PersonInput struct {
	ID int32 `path:"id" minimum:"1" doc:"Person ID"`
}

// PersonRelationsInput is GET /people/{id}/relations.
type PersonRelationsInput struct {
	ID       int32  `path:"id" minimum:"1" doc:"Person ID"`
	Relation string `query:"relation" required:"true" enum:"co_occurs_with" doc:"Relation type"`
}

// MergeInput is POST /events/merge.
type MergeInput struct{ Body EventMergeRequestDTO }

// SplitInput is POST /events/{id}/split.
type SplitInput struct {
	ID   string `path:"id" doc:"Event UUID"`
	Body EventSplitRequestDTO
}

// RemoveMemberInput is DELETE /events/{id}/members/{mediaItemId}.
type RemoveMemberInput struct {
	ID          string `path:"id" doc:"Event UUID"`
	MediaItemID string `path:"mediaItemId" doc:"Media item UUID"`
}

// AddMembersInput is POST /events/{id}/members.
type AddMembersInput struct {
	ID   string `path:"id" doc:"Event UUID"`
	Body EventAddMembersRequestDTO
}
