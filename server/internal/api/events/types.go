package events

import "server/internal/event"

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
}

type EventDetailDTO struct {
	EventSummaryDTO
	AlgorithmVersion string `json:"algorithm_version"`
	PendingRebuild   bool   `json:"pending_rebuild"`
}

type EventListPageDTO struct {
	Events     []EventSummaryDTO `json:"events"`
	NextCursor string            `json:"next_cursor,omitempty"`
}

type EventAssetDTO struct {
	Position    int64  `json:"position"`
	MediaItemID string `json:"media_item_id"`
	AssetID     string `json:"asset_id"`
}

type EventAssetsPageDTO struct {
	Assets         []EventAssetDTO `json:"assets"`
	OmittedMembers int             `json:"omitted_members"`
	NextCursor     string          `json:"next_cursor,omitempty"`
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

type EventMutationResponseDTO struct {
	Event          EventSummaryDTO `json:"event"`
	PendingRebuild bool            `json:"pending_rebuild"`
}

// EventRebuildRequestDTO selects whose Events to rebuild: the caller's
// own when owner_id is absent; another owner's only for an administrator.
type EventRebuildRequestDTO struct {
	OwnerID *int32 `json:"owner_id" required:"false"`
}

type EventRebuildAcceptedDTO struct {
	RunID             string `json:"run_id"`
	OwnerID           int32  `json:"owner_id"`
	RequestedRevision int64  `json:"requested_revision"`
}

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

type EventShareRequestDTO struct {
	Title            string  `json:"title" minLength:"1"`
	Description      *string `json:"description,omitempty"`
	ExpiresInDays    int     `json:"expires_in_days,omitempty"`
	AllowDownload    bool    `json:"allow_download,omitempty"`
	IncludeOriginals bool    `json:"include_originals,omitempty"`
}

type EventRelationsResponseDTO struct {
	Relations     []event.ResourceRelation `json:"relations"`
	Complete      bool                     `json:"complete"`
	SourceVersion string                   `json:"source_version"`
}

type EventMergeRequestDTO struct {
	EventIDs        []string `json:"event_ids" minItems:"2"`
	SurvivorEventID string   `json:"survivor_event_id" minLength:"1"`
}

type EventSplitRequestDTO struct {
	BeforeMediaItemID string `json:"before_media_item_id" minLength:"1"`
}

type EventAddMembersRequestDTO struct {
	AssetIDs []string `json:"asset_ids" minItems:"1"`
}
