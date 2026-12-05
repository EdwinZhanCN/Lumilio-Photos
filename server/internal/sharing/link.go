package sharing

import (
	"time"

	"server/internal/catalog/repo"

	"github.com/google/uuid"
)

// ShareLink is one share link as its owner and the public share operations
// see it. It never carries the token hash; the raw token is returned only by
// the create operations.
//
// ExpiresAt, CreatedAt, and UpdatedAt are always set on a stored link.
// RevokedAt and LastViewedAt are nil until the link is revoked or first
// viewed.
type ShareLink struct {
	ShareID     uuid.UUID
	Title       string
	Description *string
	SourceKind  string
	SourceRef   *string
	// AssetIDs is the snapshot taken at creation, in snapshot order.
	AssetIDs         []uuid.UUID
	AssetCount       int64
	AllowDownload    bool
	IncludeOriginals bool
	// Status is "active" or "revoked"; expiry is read from ExpiresAt.
	Status       string
	ExpiresAt    time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
	RevokedAt    *time.Time
	LastViewedAt *time.Time
	ViewCount    int64
}

func toShareLink(row repo.ShareLink) ShareLink {
	link := ShareLink{
		ShareID:          row.ShareID,
		Title:            row.Title,
		Description:      row.Description,
		SourceKind:       row.SourceKind,
		SourceRef:        row.SourceRef,
		AssetIDs:         []uuid.UUID(row.AssetIds),
		AssetCount:       row.AssetCount,
		AllowDownload:    row.AllowDownload,
		IncludeOriginals: row.IncludeOriginals,
		Status:           row.Status,
		ViewCount:        row.ViewCount,
	}
	if row.ExpiresAt.Valid {
		link.ExpiresAt = row.ExpiresAt.Time
	}
	if row.CreatedAt.Valid {
		link.CreatedAt = row.CreatedAt.Time
	}
	if row.UpdatedAt.Valid {
		link.UpdatedAt = row.UpdatedAt.Time
	}
	if row.RevokedAt.Valid {
		t := row.RevokedAt.Time
		link.RevokedAt = &t
	}
	if row.LastViewedAt.Valid {
		t := row.LastViewedAt.Time
		link.LastViewedAt = &t
	}
	return link
}

func toShareLinks(rows []repo.ShareLink) []ShareLink {
	links := make([]ShareLink, len(rows))
	for i, row := range rows {
		links[i] = toShareLink(row)
	}
	return links
}
