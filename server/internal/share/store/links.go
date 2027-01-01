package store

import (
	"fmt"
	"strings"
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/share"
)

// Links is the only Go writer of share_links: machine share-link. Create is
// event Create, Patch events UpdateSettings and Extend, Revoke event Revoke,
// Delete event Delete and RecordView event PublicAccess; AssetPurged is the
// follower of this schema. Every one loads the row, derives its state at the
// transaction's instant (share.StateOf), and writes only what the cell takes.
type Links struct{}

// NewLink is the inputs of a link: the resolved snapshot, and the seed and the
// hash of the token the caller generated. The token is not made here (it needs
// the keys). PasswordHash is "" for a link that asks for no password.
type NewLink struct {
	TokenHash        []byte
	TokenSeed        []byte
	PasswordHash     string
	Title            string
	Description      *string
	SourceKind       string
	SourceRef        *string
	AssetIDs         []id.ID
	ExpiresInDays    int
	AllowDownload    bool
	IncludeOriginals bool
}

// Settings is a partial patch of a link's settings; ExtendDays, when set, moves
// the expiry on to max(now, expiry) plus that many days (clamped).
type Settings struct {
	Title            *string
	Description      *string
	AllowDownload    *bool
	IncludeOriginals *bool
	ExtendDays       *int
}

// load reads a link of an owner; a link that is not there, or not the owner's,
// is not found (false).
func load(q db.Query, user owner.UserID, link id.ID) (share.Link, bool, error) {
	r, err := ownedLink(q, ownedLinkParams{ShareID: link.String(), OwnerID: int64(user)})
	return found(r, err)
}

func found(r linkRow, err error) (share.Link, bool, error) {
	if noRows(err) {
		return share.Link{}, false, nil
	}
	if err != nil {
		return share.Link{}, false, fmt.Errorf("read share link: %w", err)
	}
	l, err := linkOf(r)
	if err != nil {
		return share.Link{}, false, err
	}
	return l, true, nil
}

// owned reads a link of the owner and the state it is in at now; a link that is
// not there, or not the owner's, is Deleted.
func owned(q db.Query, user owner.UserID, link id.ID, now time.Time) (share.Link, share.State, error) {
	l, ok, err := load(q, user, link)
	if err != nil || !ok {
		return share.Link{}, share.Deleted, err
	}
	return l, share.StateOfLink(l, now), nil
}

// Create is POST /share-links (event Create): the snapshot is checked (legacy:
// 1 to 5000 Assets, then the source's own checks, which the caller made) and a
// new row is written active, expiring ExpiresInDays (clamped, 30 by default)
// after the transaction's instant. A new link is a new instance: no other link
// is touched.
func (Links) Create(scope owner.Scope, in NewLink) db.Write[share.Link] {
	return func(tx db.Tx) (share.Link, error) {
		user, err := userOf(scope)
		if err != nil {
			return share.Link{}, err
		}
		if !share.ValidSource(in.SourceKind) {
			return share.Link{}, fmt.Errorf("%w: unsupported source_kind %q", share.ErrInvalidSource, in.SourceKind)
		}
		if err := share.CheckSnapshot(len(in.AssetIDs)); err != nil {
			return share.Link{}, err
		}
		if len(in.TokenHash) == 0 || len(in.TokenSeed) == 0 {
			return share.Link{}, fmt.Errorf("share store: a link needs the hash and the seed of its token")
		}
		if _, err := share.DecideCreate(); err != nil {
			return share.Link{}, err
		}
		now := tx.Now()
		link := tx.NewID()
		if err := createLink(tx, createLinkParams{
			ShareID: link.String(), OwnerID: int64(user), TokenHash: in.TokenHash, TokenSeed: in.TokenSeed, PasswordHash: textOrNull(in.PasswordHash),
			Title: in.Title, Description: in.Description, SourceKind: in.SourceKind, SourceRef: in.SourceRef,
			AssetIDs: db.IDs(in.AssetIDs), AssetCount: int64(len(in.AssetIDs)),
			AllowDownload: boolInt(in.AllowDownload), IncludeOriginals: boolInt(in.IncludeOriginals),
			ExpiresAt: micros(share.ExpiryOf(now, in.ExpiresInDays)),
			CreatedAt: micros(now), // ?15: created_at and updated_at
		}); err != nil {
			return share.Link{}, fmt.Errorf("create share link: %w", err)
		}
		l, _, err := owned(tx, user, link, now)
		return l, err
	}
}

// List is GET /share-links: the owner's links, newest first, whatever their state.
func (Links) List(scope owner.Scope) db.Read[[]share.Link] {
	return func(q db.Query) ([]share.Link, error) {
		user, ok := scope.User()
		if !ok { // a scope that names no owner lists no link (userOf)
			return nil, nil
		}
		rows, err := listLinks(q, listLinksParams{OwnerID: int64(user)})
		if err != nil {
			return nil, fmt.Errorf("list share links: %w", err)
		}
		var out []share.Link
		for _, r := range rows {
			l, err := linkOf(linkRow(r))
			if err != nil {
				return nil, fmt.Errorf("list share links: %w", err)
			}
			out = append(out, l)
		}
		return out, nil
	}
}

// Get is GET /share-links/{id}: the owner reads a link in any state, expired
// and revoked ones too. Another owner's or a missing one is share.ErrNotFound.
func (Links) Get(scope owner.Scope, link id.ID) db.Read[share.Link] {
	return func(q db.Query) (share.Link, error) {
		user, err := userOf(scope)
		if err != nil {
			return share.Link{}, err
		}
		l, ok, err := load(q, user, link)
		if err != nil {
			return share.Link{}, err
		}
		if !ok {
			return share.Link{}, share.ErrNotFound
		}
		return l, nil
	}
}

// Grant is the proof of a token read: the link a token named while it was
// active. Only Resolve makes one (its field is unexported), so a function that
// takes a Grant is reachable only through a token, which authorizes without an
// owner (DESIGN 6.3 "Token access", INV-07; amendment 443). The zero Grant is
// refused before any statement.
type Grant struct {
	link   share.Link
	sharer string
}

// Link is the link the token resolved to.
func (g Grant) Link() share.Link { return g.link }

// Sharer is the display name of the link's owner, "" when they set none of
// their own.
func (g Grant) Sharer() string { return g.sharer }

// Resolve authorizes a token (event PublicAccess): the link of the hash, only
// while it is active and not expired at now, as a Grant. An unknown token is
// share.ErrNotFound; one that was good says what became of it, share.ErrExpired
// or share.ErrRevoked, which only its holder can ask. A password is not checked
// here: share/ops does before it uses a Grant.
func (Links) Resolve(tokenHash []byte, now time.Time) db.Read[Grant] {
	return func(q db.Query) (Grant, error) {
		l, state, err := byToken(q, tokenHash, now)
		if err != nil {
			return Grant{}, err
		}
		if err := share.DecideAccess(state); err != nil {
			return Grant{}, err
		}
		name, err := sharer(q, sharerParams{UserID: int64(l.Owner)})
		if err != nil {
			return Grant{}, fmt.Errorf("read the owner of a share link: %w", err)
		}
		return Grant{link: l, sharer: strings.TrimSpace(name.Name)}, nil
	}
}

func byToken(q db.Query, tokenHash []byte, now time.Time) (share.Link, share.State, error) {
	if len(tokenHash) == 0 {
		return share.Link{}, share.Deleted, nil
	}
	r, err := tokenLink(q, tokenLinkParams{TokenHash: tokenHash})
	l, ok, err := found(linkRow(r), err)
	if err != nil || !ok {
		return share.Link{}, share.Deleted, err
	}
	return l, share.StateOfLink(l, now), nil
}

// RecordView counts one view of the granted link (event PublicAccess, the
// metadata endpoint only): view_count + 1 and last_viewed_at at the
// transaction's instant. The state is derived again at that instant; a link
// that stopped being active since the grant was made is refused as Resolve
// refuses it and counts nothing, as does the zero Grant. It returns the link as counted.
func (Links) RecordView(g Grant) db.Write[share.Link] {
	return func(tx db.Tx) (share.Link, error) {
		if g.link.ID.IsZero() {
			return share.Link{}, share.ErrNotFound
		}
		link, user := g.link.ID, g.link.Owner
		l, ok, err := load(tx, user, link)
		if err != nil {
			return share.Link{}, err
		}
		state := share.Deleted
		if ok {
			state = share.StateOfLink(l, tx.Now())
		}
		if err := share.DecideAccess(state); err != nil {
			return share.Link{}, err
		}
		if err := recordView(tx, recordViewParams{ShareID: link.String(), OwnerID: int64(user), LastViewedAt: micros(tx.Now())}); err != nil {
			return share.Link{}, fmt.Errorf("record share view: %w", err)
		}
		l, _, err = load(tx, user, link)
		return l, err
	}
}

// Patch is PATCH /share-links/{id}: the title, description and flags are written
// (event UpdateSettings, always, so updated_at moves), then, when ExtendDays is
// set, the expiry (event Extend, from the state the first step left).
func (Links) Patch(scope owner.Scope, link id.ID, in Settings) db.Write[share.Link] {
	return func(tx db.Tx) (share.Link, error) {
		user, err := userOf(scope)
		if err != nil {
			return share.Link{}, err
		}
		now := tx.Now()
		cur, from, err := owned(tx, user, link, now)
		if err != nil {
			return share.Link{}, err
		}
		after := share.StateOf(cur.Status, cur.ExpiresAt, now) // the settings move no expiry
		if _, err := share.DecideSettings(from, after); err != nil {
			return share.Link{}, err
		}
		title, description, allow, orig := cur.Title, cur.Description, cur.AllowDownload, cur.IncludeOriginals
		if in.Title != nil {
			title = *in.Title
		}
		if in.Description != nil {
			description = in.Description
		}
		if in.AllowDownload != nil {
			allow = *in.AllowDownload
		}
		if in.IncludeOriginals != nil {
			orig = *in.IncludeOriginals
		}
		if err := updateSettings(tx, updateSettingsParams{
			ShareID: link.String(), OwnerID: int64(user), Title: title, Description: description,
			AllowDownload: boolInt(allow), IncludeOriginals: boolInt(orig), UpdatedAt: micros(now),
		}); err != nil {
			return share.Link{}, fmt.Errorf("update share link settings: %w", err)
		}
		if in.ExtendDays != nil {
			expires := share.ExtendedExpiry(cur.ExpiresAt, now, *in.ExtendDays)
			if _, err := share.DecideExtend(after, share.StateOf(cur.Status, expires, now)); err != nil {
				return share.Link{}, err
			}
			if err := extendLink(tx, extendLinkParams{
				ShareID: link.String(), OwnerID: int64(user), ExpiresAt: micros(expires), UpdatedAt: micros(now),
			}); err != nil {
				return share.Link{}, fmt.Errorf("extend share link: %w", err)
			}
		}
		l, _, err := owned(tx, user, link, now)
		return l, err
	}
}

// Revoke is POST /share-links/{id}/revoke (event Revoke): any link of the owner
// becomes revoked. revoked_at is set at the transaction's instant unless the link
// already has one (COALESCE: the first revocation keeps it, QUESTIONS E256);
// updated_at always moves, as in the old statement. One statement, no branch on
// the state.
func (Links) Revoke(scope owner.Scope, link id.ID) db.Write[share.Link] {
	return func(tx db.Tx) (share.Link, error) {
		user, err := userOf(scope)
		if err != nil {
			return share.Link{}, err
		}
		now := tx.Now()
		_, from, err := owned(tx, user, link, now)
		if err != nil {
			return share.Link{}, err
		}
		if _, err := share.DecideRevoke(from); err != nil {
			return share.Link{}, err
		}
		if err := revokeLink(tx, revokeLinkParams{
			ShareID: link.String(), OwnerID: int64(user),
			UpdatedAt: micros(now), // ?3: revoked_at (unless set) and updated_at
		}); err != nil {
			return share.Link{}, fmt.Errorf("revoke share link: %w", err)
		}
		l, _, err := owned(tx, user, link, now)
		return l, err
	}
}

// Delete is DELETE /share-links/{id} (event Delete): a revoked or expired link
// of the owner is removed; an active one is share.ErrNotDeletable and a missing
// one share.ErrNotFound.
func (Links) Delete(scope owner.Scope, link id.ID) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		user, err := userOf(scope)
		if err != nil {
			return struct{}{}, err
		}
		_, from, err := owned(tx, user, link, tx.Now())
		if err != nil {
			return struct{}{}, err
		}
		if _, err := share.DecideDelete(from); err != nil {
			return struct{}{}, err
		}
		if err := deleteLink(tx, deleteLinkParams{ShareID: link.String(), OwnerID: int64(user)}); err != nil {
			return struct{}{}, fmt.Errorf("delete share link: %w", err)
		}
		return struct{}{}, nil
	}
}
