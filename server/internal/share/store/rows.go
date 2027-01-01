package store

import (
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/share"
)

// userOf is the one owner a call of this store acts for. Every row here has an
// owner, so a scope that names none (Everyone, System, the invalid one) sees no
// link: the old queries were all scoped to the concrete user, and the owner
// column is bound from the scope, never from an integer of the caller's own
// (DESIGN 6.3, INV-07).
func userOf(scope owner.Scope) (owner.UserID, error) {
	u, ok := scope.User()
	if !ok {
		return 0, share.ErrNotFound
	}
	return u, nil
}

func noRows(err error) bool { return errors.Is(err, db.ErrNoRows) }

func micros(t time.Time) db.Time { return db.TimeOf(t) }

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func textOrNull(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func parseID(s string) (id.ID, error) {
	v, err := id.Parse(s)
	if err != nil {
		return id.ID{}, fmt.Errorf("share store: bad identifier %q: %w", s, err)
	}
	return v, nil
}

// linkRow is the row of a link as every read of queries.sql returns it
// (ownedLinkRow, tokenLinkRow and listLinksRow have the same columns).
type linkRow = ownedLinkRow

func linkOf(r linkRow) (share.Link, error) {
	link, err := parseID(r.ShareID)
	if err != nil {
		return share.Link{}, err
	}
	l := share.Link{
		ID: link, Owner: owner.UserID(r.OwnerID), TokenSeed: r.TokenSeed, Title: r.Title, Description: r.Description,
		SourceKind: r.SourceKind, SourceRef: r.SourceRef, AssetIDs: r.AssetIDs, AssetCount: r.AssetCount,
		AllowDownload: r.AllowDownload != 0, IncludeOriginals: r.IncludeOriginals != 0, Status: r.Status,
		ExpiresAt: r.ExpiresAt.Time, CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time, ViewCount: r.ViewCount,
	}
	if r.PasswordHash != nil {
		l.PasswordHash = *r.PasswordHash
	}
	if r.RevokedAt.Valid {
		l.RevokedAt = r.RevokedAt.Time
	}
	if r.LastViewedAt.Valid {
		l.LastViewedAt = r.LastViewedAt.Time
	}
	return l, nil
}
