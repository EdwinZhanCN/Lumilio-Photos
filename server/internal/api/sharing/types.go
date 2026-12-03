package sharing

import (
	"time"

	"server/internal/api/dto"
)

// ShareLinkDTO and CreateShareLinkResponseDTO stay in api/dto while the
// Event share operation (a gin handler until B11g) also returns them.

// CreateShareLinkRequestDTO represents the request to create a share link.
// asset_ids is required only when source_kind is "asset_snapshot"; for
// "album"/"person"/"utility_query"/"pin", source_ref identifies the source and
// the backend resolves the asset snapshot server-side.
type CreateShareLinkRequestDTO struct {
	Title            string   `json:"title" minLength:"1"`
	Description      *string  `json:"description,omitempty"`
	SourceKind       string   `json:"source_kind" enum:"asset_snapshot,album,person,utility_query,pin"`
	SourceRef        *string  `json:"source_ref,omitempty"`
	AssetIDs         []string `json:"asset_ids,omitempty"`
	ExpiresInDays    int      `json:"expires_in_days,omitempty" example:"30" minimum:"1" maximum:"365"`
	AllowDownload    bool     `json:"allow_download,omitempty"`
	IncludeOriginals bool     `json:"include_originals,omitempty"`
}

// UpdateShareLinkRequestDTO represents a patch to an existing share link's
// settings. ExtendDays, when set, moves expires_at to
// max(now, expires_at) + N days.
type UpdateShareLinkRequestDTO struct {
	Title            *string `json:"title,omitempty"`
	Description      *string `json:"description,omitempty"`
	AllowDownload    *bool   `json:"allow_download,omitempty"`
	IncludeOriginals *bool   `json:"include_originals,omitempty"`
	ExtendDays       *int    `json:"extend_days,omitempty" example:"30" minimum:"1" maximum:"365"`
}

// ListShareLinksResponseDTO represents the response for listing owner share links.
type ListShareLinksResponseDTO struct {
	Items []dto.ShareLinkDTO `json:"items"`
}

// PublicShareMetadataDTO is the de-sensitized metadata served to public share
// viewers. It never includes owner, source, or internal identifiers.
type PublicShareMetadataDTO struct {
	Title            string    `json:"title"`
	Description      *string   `json:"description,omitempty"`
	AssetCount       int       `json:"asset_count"`
	AllowDownload    bool      `json:"allow_download"`
	IncludeOriginals bool      `json:"include_originals" doc:"Whether per-asset original downloads are available; the original operation requires both this and allow_download. A policy flag, not sensitive."`
	ExpiresAt        time.Time `json:"expires_at"`
	CreatedAt        time.Time `json:"created_at"`
}

// PublicAssetDTO is the minimal, de-sensitized asset shape served to public
// share viewers: no owner_id, storage_path, original_filename, hash, or EXIF.
type PublicAssetDTO struct {
	AssetID   string     `json:"asset_id"`
	Type      string     `json:"type" enum:"PHOTO,VIDEO,AUDIO"`
	Width     *int32     `json:"width,omitempty"`
	Height    *int32     `json:"height,omitempty"`
	Duration  *float64   `json:"duration,omitempty"`
	TakenTime *time.Time `json:"taken_time,omitempty"`
}

// PublicShareAssetListRequestDTO is the pagination-only request for browsing
// a public share. v1 is browse-only in date order; no filter/search/sort.
type PublicShareAssetListRequestDTO struct {
	Limit  int `json:"limit,omitempty" example:"50" minimum:"1" maximum:"200"`
	Offset int `json:"offset,omitempty" example:"0" minimum:"0"`
}

// PublicShareAssetListResponseDTO is one page of a public share's asset list.
type PublicShareAssetListResponseDTO struct {
	Items  []PublicAssetDTO `json:"items"`
	Total  int              `json:"total"`
	Limit  int              `json:"limit"`
	Offset int              `json:"offset"`
}

// PublicShareDownloadRequestDTO optionally scopes a zip download to a subset
// of the share's assets; an empty/omitted asset_ids downloads the whole share.
type PublicShareDownloadRequestDTO struct {
	AssetIDs []string `json:"asset_ids,omitempty"`
}
