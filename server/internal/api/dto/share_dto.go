package dto

import (
	"time"

	"server/internal/catalog/repo"
)

// The share link responses are shared by the share-link operations
// (api/sharing) and the Event share operation, a gin handler until B11g.

// ShareLinkDTO represents a share link's owner-facing metadata. It never
// includes the token or token hash; the raw token is only ever returned once,
// embedded in CreateShareLinkResponseDTO.
type ShareLinkDTO struct {
	ShareID          string     `json:"share_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	Title            string     `json:"title"`
	Description      *string    `json:"description,omitempty"`
	SourceKind       string     `json:"source_kind" enums:"asset_snapshot,album,person,utility_query,pin" enum:"asset_snapshot,album,person,utility_query,pin"`
	SourceRef        *string    `json:"source_ref,omitempty"`
	AssetCount       int        `json:"asset_count"`
	AllowDownload    bool       `json:"allow_download"`
	IncludeOriginals bool       `json:"include_originals"`
	Status           string     `json:"status" enums:"active,revoked" enum:"active,revoked"`
	ExpiresAt        time.Time  `json:"expires_at"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
	RevokedAt        *time.Time `json:"revoked_at,omitempty"`
	LastViewedAt     *time.Time `json:"last_viewed_at,omitempty"`
	ViewCount        int64      `json:"view_count"`
}

// ToShareLinkDTO converts a repo.ShareLink row into its owner-facing DTO.
func ToShareLinkDTO(l repo.ShareLink) ShareLinkDTO {
	out := ShareLinkDTO{
		ShareID:          l.ShareID.String(),
		Title:            l.Title,
		Description:      l.Description,
		SourceKind:       l.SourceKind,
		SourceRef:        l.SourceRef,
		AssetCount:       int(l.AssetCount),
		AllowDownload:    l.AllowDownload,
		IncludeOriginals: l.IncludeOriginals,
		Status:           l.Status,
		ViewCount:        l.ViewCount,
	}
	if l.ExpiresAt.Valid {
		out.ExpiresAt = l.ExpiresAt.Time
	}
	if l.CreatedAt.Valid {
		out.CreatedAt = l.CreatedAt.Time
	}
	if l.UpdatedAt.Valid {
		out.UpdatedAt = l.UpdatedAt.Time
	}
	if l.RevokedAt.Valid {
		t := l.RevokedAt.Time
		out.RevokedAt = &t
	}
	if l.LastViewedAt.Valid {
		t := l.LastViewedAt.Time
		out.LastViewedAt = &t
	}
	return out
}

// CreateShareLinkResponseDTO is returned once at creation time; it is the
// only response that ever includes the raw share token.
type CreateShareLinkResponseDTO struct {
	ShareLinkDTO
	Token string `json:"token" example:"7yQhF3z9k2mN8pXeR5tVwL1sJ4bC6dA0"`
}
