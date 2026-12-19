// Package store is the reads of the media unit: what the catalog says of an
// Asset's bytes (its type, its copies, the Repositories they are in) and of a
// thumbnail's artifact. The unit owns no table, so there is no schema and no
// writer; every statement is a SELECT of queries.sql, and every one that names
// an owner table takes the owner.Scope the request's access decision gave
// (DESIGN 6.3, amendment 445).
package store

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/pipeline"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// ErrNoAsset is an Asset that is not there or not in the scope.
var ErrNoAsset = errors.New("media: asset not found")

// ErrNoThumbnail is an Asset with no thumbnail of the size.
var ErrNoThumbnail = errors.New("media: thumbnail not found")

// Media is the unit's reads.
type Media struct{}

// Copy is one file entry of an Asset, in any state, and the reachability of
// its Repository. Found is false when the entry's Repository row cannot be
// read: the old availability's GetRepository failed there (legacy:
// assets/availability.go:44-69).
type Copy struct {
	Repository id.ID
	Reach      storage.ReachState
	Found      bool
}

// Place is one present file entry of an Asset and the Repository it is in.
// Found is false when the Repository row cannot be read: the old OpenAsset
// counted that entry as one that does not open and tried the next (legacy:
// storage/locations/resolver.go:96-100).
type Place struct {
	Path         string
	RepositoryID id.ID
	Found        bool
	Repository   storagestore.Repo
}

// Located is an Asset in any lifecycle state with the facts the media routes
// decide on and the places its original is in, in the order media I/O prefers
// (repository, path; legacy: ListPresentRepositoryEntriesForAsset).
type Located struct {
	Asset            id.ID
	Type             asset.Type
	MimeType         string
	OriginalFilename string
	Content          id.ID
	Lifecycle        asset.LifecycleState
	// Copies are every file entry, in any state: the facts of
	// media.Availability.
	Copies []Copy
	Places []Place
}

// Locate reads an Asset as the scope sees it, whatever its lifecycle state
// (legacy: GetAssetAny), with its copies and its present files. ErrNoAsset when
// it is not there.
func (Media) Locate(sc owner.Scope, aid id.ID) db.Read[Located] {
	return func(q db.Query) (Located, error) {
		arg, ok := ownerArg(sc)
		if !ok {
			return Located{}, ErrNoAsset
		}
		row, err := locateAsset(q, locateAssetParams{AssetID: aid.String(), OwnerID: arg})
		if errors.Is(err, db.ErrNoRows) {
			return Located{}, ErrNoAsset
		}
		if err != nil {
			return Located{}, fmt.Errorf("read the Asset of a media request: %w", err)
		}
		l := Located{Asset: aid, Type: asset.Type(row.Type), MimeType: row.MimeType, OriginalFilename: row.OriginalFilename,
			Lifecycle: asset.LifecycleState(row.LifecycleState)}
		if l.Content, err = parseID(row.ContentID); err != nil {
			return Located{}, err
		}
		copies, err := assetCopies(q, assetCopiesParams{AssetID: aid.String()})
		if err != nil {
			return Located{}, fmt.Errorf("read the copies of an Asset: %w", err)
		}
		for _, c := range copies {
			rid, err := parseID(c.RepositoryID)
			if err != nil {
				return Located{}, err
			}
			cp := Copy{Repository: rid, Found: c.Reachability != nil}
			if cp.Found {
				cp.Reach = storage.ReachState(*c.Reachability)
			}
			l.Copies = append(l.Copies, cp)
		}
		files, err := presentFiles(q, presentFilesParams{AssetID: aid.String()})
		if err != nil {
			return Located{}, fmt.Errorf("read the files of an Asset: %w", err)
		}
		for _, f := range files {
			rid, err := parseID(f.RepositoryID)
			if err != nil {
				return Located{}, err
			}
			r, err := (storagestore.Repositories{}).ByID(rid)(q)
			if err != nil {
				return Located{}, err
			}
			l.Places = append(l.Places, Place{Path: f.Path, RepositoryID: rid, Found: r.Found, Repository: r.Repo})
		}
		return l, nil
	}
}

// ThumbnailPlace is the artifact of a thumbnail and the Repository it is in.
type ThumbnailPlace struct {
	pipelinestore.Thumbnail
	Repository storagestore.Repo
}

// Thumbnail reads the artifact of an Asset at a size, for an Asset the scope
// sees in any lifecycle state (legacy: GetThumbnailByAssetIDAndSize). The row
// has no owner of its own: the Asset it belongs to is read in the scope first.
// ErrNoAsset or ErrNoThumbnail when there is none; storage.ErrRepositoryNotFound
// when the row names no Repository that can be read (the old server's
// "repository cannot be resolved").
func (Media) Thumbnail(sc owner.Scope, aid id.ID, size pipeline.ThumbnailSize) db.Read[ThumbnailPlace] {
	return func(q db.Query) (ThumbnailPlace, error) {
		arg, ok := ownerArg(sc)
		if !ok {
			return ThumbnailPlace{}, ErrNoAsset
		}
		_, err := assetInScope(q, assetInScopeParams{AssetID: aid.String(), OwnerID: arg})
		if errors.Is(err, db.ErrNoRows) {
			return ThumbnailPlace{}, ErrNoAsset
		}
		if err != nil {
			return ThumbnailPlace{}, fmt.Errorf("read the Asset of a thumbnail: %w", err)
		}
		t, err := (pipelinestore.Thumbnails{}).Get(aid, size)(q)
		if err != nil {
			return ThumbnailPlace{}, err
		}
		if !t.Found {
			return ThumbnailPlace{}, ErrNoThumbnail
		}
		if t.Repository.IsZero() {
			return ThumbnailPlace{}, fmt.Errorf("%w: the thumbnail names none", storage.ErrRepositoryNotFound)
		}
		r, err := (storagestore.Repositories{}).ByID(t.Repository)(q)
		if err != nil {
			return ThumbnailPlace{}, err
		}
		if !r.Found {
			return ThumbnailPlace{}, fmt.Errorf("%w: %s", storage.ErrRepositoryNotFound, t.Repository)
		}
		return ThumbnailPlace{Thumbnail: t.Thumbnail, Repository: r.Repo}, nil
	}
}

// ownerArg is the owner filter a statement binds from the scope (DESIGN 6.3,
// INV-07): NULL for Everyone and System, the user's id for an Of scope. The
// invalid scope sees nothing.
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
		return id.ID{}, fmt.Errorf("media: stored identifier %q: %w", s, err)
	}
	return v, nil
}
