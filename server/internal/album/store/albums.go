package store

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/album"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	speciesstore "lumilio.dev/server/internal/species/store"
)

// Albums is the only Go writer of albums and album_assets.
type Albums struct{}

// ErrScope refuses a statement made in a scope that names no user where the
// statement binds one: a create or a list is of one user (legacy: signedInUser).
var ErrScope = errors.New("album: this statement is made in the scope of one user")

func noRows(err error) bool { return errors.Is(err, db.ErrNoRows) }

// ownerArg is the owner filter a statement binds from the scope (INV-07): NULL
// for Everyone and System, the user's id for an Of scope. The invalid scope sees
// nothing, so ok is false.
func ownerArg(sc owner.Scope) (arg *int64, ok bool) {
	if u, one := sc.User(); one {
		v := int64(u)
		return &v, true
	}
	if sc.IsEveryone() || sc.IsSystem() {
		return nil, true
	}
	return nil, false
}

func parseID(s string) (id.ID, error) {
	v, err := id.Parse(s)
	if err != nil {
		return id.ID{}, fmt.Errorf("album: stored identifier %q: %w", s, err)
	}
	return v, nil
}

func optionalID(s *string) (id.ID, error) {
	if s == nil {
		return id.ID{}, nil
	}
	return parseID(*s)
}

// idArg binds an Asset id, NULL for none.
func idArg(v id.ID) *string {
	if v.IsZero() {
		return nil
	}
	s := v.String()
	return &s
}

// repositoryArg is the Repository an Asset list is narrowed to, NULL for none.
func repositoryArg(v id.ID) *string { return idArg(v) }

// albumRow is the columns of an album as every statement that reads one
// returns them.
type albumRow struct {
	AlbumID      int64
	UserID       int64
	AlbumName    string
	CreatedAt    db.Time
	UpdatedAt    db.Time
	Description  *string
	CoverAssetID *string
	AlbumType    string
}

func (r albumRow) album() (album.Album, error) {
	cover, err := optionalID(r.CoverAssetID)
	if err != nil {
		return album.Album{}, err
	}
	return album.Album{
		ID: album.ID(r.AlbumID), Owner: owner.UserID(r.UserID), Name: r.AlbumName, Description: r.Description, Cover: cover,
		Type: album.Type(r.AlbumType), CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}, nil
}

// summaryRow is an album with its count and the Asset its cover shows.
type summaryRow struct {
	albumRow
	AssetCount          int64
	DisplayCoverAssetID *string
}

func (r summaryRow) summary() (album.Summary, error) {
	a, err := r.album()
	if err != nil {
		return album.Summary{}, err
	}
	display, err := optionalID(r.DisplayCoverAssetID)
	if err != nil {
		return album.Summary{}, err
	}
	return album.Summary{Album: a, AssetCount: r.AssetCount, DisplayCover: display}, nil
}

// OwnerOf is the request path's one unscoped read of albums: the owner of an
// album, and nothing else, so the route can answer 404 before 403 as the old
// ownedAlbum did (legacy: api/assets/albums.go:456-468). album.ErrNotFound when
// there is none. It is the third and last recorded unscoped owner read of
// DESIGN 6.3 (after share Links.Resolve and asset Assets.OwnerOf; amendment
// 461). A request reads and writes the album only in the scope asset.Authorize
// returns for this owner.
func (Albums) OwnerOf(aid album.ID) db.Read[owner.UserID] {
	return func(q db.Query) (owner.UserID, error) {
		row, err := albumOwner(q, albumOwnerParams{AlbumID: int64(aid)})
		if err != nil {
			if noRows(err) {
				return 0, album.ErrNotFound
			}
			return 0, err
		}
		return owner.UserID(row.UserID), nil
	}
}

func get(q db.Query, sc owner.Scope, aid album.ID) (album.Album, error) {
	arg, ok := ownerArg(sc)
	if !ok {
		return album.Album{}, album.ErrNotFound
	}
	row, err := getAlbum(q, getAlbumParams{AlbumID: int64(aid), OwnerID: arg})
	if err != nil {
		if noRows(err) {
			return album.Album{}, album.ErrNotFound
		}
		return album.Album{}, err
	}
	return albumRow(row).album()
}

// Get reads an album the scope sees (legacy GetAlbumByID); album.ErrNotFound
// otherwise.
func (Albums) Get(sc owner.Scope, aid album.ID) db.Read[album.Album] {
	return func(q db.Query) (album.Album, error) { return get(q, sc, aid) }
}

// Summary reads an album the scope sees with its count and display cover,
// counting only the Assets present in repository when it is not zero (legacy
// GetAlbumByIDScoped); album.ErrNotFound otherwise.
func (Albums) Summary(sc owner.Scope, aid album.ID, repository id.ID) db.Read[album.Summary] {
	return func(q db.Query) (album.Summary, error) {
		arg, ok := ownerArg(sc)
		if !ok {
			return album.Summary{}, album.ErrNotFound
		}
		row, err := albumSummary(q, albumSummaryParams{RepositoryID: repositoryArg(repository), AlbumID: int64(aid), OwnerID: arg})
		if err != nil {
			if noRows(err) {
				return album.Summary{}, album.ErrNotFound
			}
			return album.Summary{}, err
		}
		return summaryRow{
			albumRow: albumRow{AlbumID: row.AlbumID, UserID: row.UserID, AlbumName: row.AlbumName, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
				Description: row.Description, CoverAssetID: row.CoverAssetID, AlbumType: row.AlbumType},
			AssetCount: row.AssetCount, DisplayCoverAssetID: row.DisplayCoverAssetID,
		}.summary()
	}
}

// Page is a page of a user's albums and their total.
type Page struct {
	Albums []album.Summary
	Total  int64
}

// List is a page of the albums of the scope's user, newest first, and their
// total; with a Repository, only the albums that have an active Asset present
// there or whose chosen cover is one (legacy: CountAlbumsByUserScoped,
// GetAlbumsByUserScoped). The scope must be one user's: the old list was always
// the caller's own, an administrator's too.
func (Albums) List(sc owner.Scope, repository id.ID, limit, offset int64) db.Read[Page] {
	return func(q db.Query) (Page, error) {
		user, one := sc.User()
		if !one {
			return Page{}, ErrScope
		}
		repo := repositoryArg(repository)
		total, err := countAlbums(q, countAlbumsParams{UserID: int64(user), RepositoryID: repo})
		if err != nil {
			return Page{}, fmt.Errorf("count albums of user %d: %w", user, err)
		}
		rows, err := listAlbums(q, listAlbumsParams{RepositoryID: repo, UserID: int64(user), Offset: offset, Limit: limit})
		if err != nil {
			return Page{}, fmt.Errorf("list albums of user %d: %w", user, err)
		}
		page := Page{Total: total.Total}
		for _, row := range rows {
			s, err := summaryRow{
				albumRow: albumRow{AlbumID: row.AlbumID, UserID: row.UserID, AlbumName: row.AlbumName, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
					Description: row.Description, CoverAssetID: row.CoverAssetID, AlbumType: row.AlbumType},
				AssetCount: row.AssetCount, DisplayCoverAssetID: row.DisplayCoverAssetID,
			}.summary()
			if err != nil {
				return Page{}, err
			}
			page.Albums = append(page.Albums, s)
		}
		return page, nil
	}
}

// checkCover is the foreign key of albums.cover_asset_id, asked before the
// statement so that the refusal is the unit's (album.ErrInvalid) and not a
// driver's: any Asset is a cover, another user's and a trashed one included
// (scenario albums-owner-scope, albums-asset-lifecycle).
func checkCover(q db.Query, cover id.ID) error {
	if cover.IsZero() {
		return nil
	}
	if _, err := coverExists(q, coverExistsParams{AssetID: cover.String()}); err != nil {
		if noRows(err) {
			return album.ErrInvalid
		}
		return err
	}
	return nil
}

// Create is the old CreateAlbum in the scope of its owner: the default type
// unless one is named, and the refusals of the catalog (album.ErrInvalid for a
// type outside the CHECK and for a cover that names no Asset). The summary is
// the new album with no Assets, showing its chosen cover.
func (Albums) Create(sc owner.Scope, n album.NewAlbum) db.Write[album.Summary] {
	return func(tx db.Tx) (album.Summary, error) {
		user, one := sc.User()
		if !one {
			return album.Summary{}, ErrScope
		}
		row, err := album.DecideCreate(n)
		if err != nil {
			return album.Summary{}, err
		}
		if err := checkCover(tx, row.Cover); err != nil {
			return album.Summary{}, err
		}
		now := db.TimeOf(tx.Now())
		created, err := createAlbum(tx, createAlbumParams{
			UserID: int64(user), AlbumName: row.Name, Description: row.Description, CoverAssetID: idArg(row.Cover),
			AlbumType: string(row.Type), CreatedAt: now,
		})
		if err != nil {
			return album.Summary{}, fmt.Errorf("create album: %w", err)
		}
		return album.Summary{
			Album: album.Album{ID: album.ID(created.AlbumID), Owner: user, Name: row.Name, Description: row.Description, Cover: row.Cover,
				Type: row.Type, CreatedAt: now.Time, UpdatedAt: now.Time},
			DisplayCover: row.Cover,
		}, nil
	}
}

// Updated is what an update did: the album as it is now, and whether it
// became a bio album (the caller then queues its photos for BioCLIP).
type Updated struct {
	Summary  album.Summary
	Promoted bool
}

// Update is the old UpdateAlbum: cur is the album as the command read it before
// its transaction (the type changes are decided against that read), changes are
// applied with album.DecidePatch, the row is written, and an album that stops
// being a bio album clears the predictions of the Assets that are in no other
// one (DESIGN 6.3, amendment 459), after the album's UPDATE, ordered by
// asset_id. The summary shows the chosen cover and counts the active Assets.
func (Albums) Update(sc owner.Scope, cur album.Album, ch album.Changes) db.Write[Updated] {
	return func(tx db.Tx) (Updated, error) {
		p, err := album.DecidePatch(cur, ch)
		if err != nil {
			return Updated{}, err
		}
		stored, err := get(tx, sc, cur.ID)
		if err != nil {
			return Updated{}, err
		}
		if err := checkCover(tx, p.Cover); err != nil {
			return Updated{}, err
		}
		now := db.TimeOf(tx.Now())
		n, err := updateAlbum(tx, updateAlbumParams{
			AlbumName: p.Name, Description: p.Description, CoverAssetID: idArg(p.Cover), AlbumType: string(p.Type),
			UpdatedAt: now, AlbumID: int64(cur.ID),
		})
		if err != nil {
			return Updated{}, fmt.Errorf("update album %d: %w", cur.ID, err)
		}
		if n == 0 {
			return Updated{}, album.ErrNotFound
		}
		if p.Demoted {
			if err := clearLeaving(tx, cur.ID); err != nil {
				return Updated{}, err
			}
		}
		count, err := countActiveMembers(tx, countActiveMembersParams{AlbumID: int64(cur.ID)})
		if err != nil {
			return Updated{}, err
		}
		out := album.Album{ID: cur.ID, Owner: stored.Owner, Name: p.Name, Description: p.Description, Cover: p.Cover, Type: p.Type,
			CreatedAt: stored.CreatedAt, UpdatedAt: now.Time}
		return Updated{Summary: album.Summary{Album: out, AssetCount: count.Members, DisplayCover: p.Cover}, Promoted: p.Promoted}, nil
	}
}

// leaving selects the Assets of an album that are in no other bio album, in
// asset order (legacy: species.sql DeleteSpeciesPredictionsLeavingBioAlbum's
// selection, DESIGN 6.3).
func leaving(q db.Query, aid album.ID) ([]id.ID, error) {
	rows, err := leavingBio(q, leavingBioParams{AlbumID: int64(aid)})
	if err != nil {
		return nil, err
	}
	out := make([]id.ID, 0, len(rows))
	for _, r := range rows {
		v, err := parseID(r.AssetID)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// clearLeaving clears the predictions of the Assets that leave their last bio
// album with this one (speciesstore.ClearPredictions; amendment 459).
func clearLeaving(tx db.Tx, aid album.ID) error {
	assets, err := leaving(tx, aid)
	if err != nil {
		return fmt.Errorf("select the assets leaving bio album %d: %w", aid, err)
	}
	for _, a := range assets {
		if err := speciesstore.ClearPredictions(tx, a); err != nil {
			return err
		}
	}
	return nil
}

// Delete is the old DeleteAlbum: cur is the album as the command read it. A bio
// album first clears the predictions of the Assets that are in no other bio
// album, then the album goes and its memberships with it (CASCADE).
func (Albums) Delete(sc owner.Scope, cur album.Album) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		if _, err := get(tx, sc, cur.ID); err != nil {
			return struct{}{}, err
		}
		if cur.Type == album.Bio {
			if err := clearLeaving(tx, cur.ID); err != nil {
				return struct{}{}, err
			}
		}
		if err := deleteAlbum(tx, deleteAlbumParams{AlbumID: int64(cur.ID)}); err != nil {
			return struct{}{}, fmt.Errorf("delete album %d: %w", cur.ID, err)
		}
		return struct{}{}, nil
	}
}
