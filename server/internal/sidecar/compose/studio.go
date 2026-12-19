package compose

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// ErrNoAsset is an Asset that is not there, not active, or not the scope's
// (legacy: GetAsset answers an active Asset only; a missing row is a 404).
var ErrNoAsset = errors.New("sidecar compose: asset not found")

// Studio reads what the Studio edit sidecar routes need of an Asset.
type Studio struct{}

// Place is one present file entry of an Asset and the Repository it is in.
type Place struct {
	Entry      id.ID
	Path       string
	Repository storagestore.Repo
}

// Located is an active Asset with the facts the Studio record describes and
// the places its original is in, in the order media I/O prefers
// (repository, path; legacy: ListPresentRepositoryEntriesForAsset).
type Located struct {
	Asset            id.ID
	OriginalFilename string
	MimeType         string
	Width, Height    *int64
	Hash             string
	Size             int64
	Places           []Place
}

// Locate reads an active Asset, its content identity and its present file
// entries with their Repositories, as the scope sees them. ErrNoAsset when the
// Asset is not active or is not in the scope.
func (Studio) Locate(sc owner.Scope, aid id.ID) db.Read[Located] {
	return func(q db.Query) (Located, error) {
		l := Located{Asset: aid}
		ownerID, ok := ownerArg(sc)
		if !ok {
			return Located{}, ErrNoAsset
		}
		a, err := studioAsset(q, studioAssetParams{AssetID: aid.String(), OwnerID: ownerID})
		if errors.Is(err, db.ErrNoRows) {
			return Located{}, ErrNoAsset
		}
		if err != nil {
			return Located{}, fmt.Errorf("read the Asset of a Studio record: %w", err)
		}
		l.OriginalFilename, l.MimeType, l.Width, l.Height, l.Hash, l.Size = a.OriginalFilename, a.MimeType, a.Width, a.Height, a.FullHash, a.FileSize
		found, err := studioEntries(q, studioEntriesParams{AssetID: aid.String()})
		if err != nil {
			return Located{}, fmt.Errorf("read the entries of a Studio record: %w", err)
		}
		for _, x := range found {
			eid, err := parseID(x.EntryID)
			if err != nil {
				return Located{}, err
			}
			rid, err := parseID(x.RepositoryID)
			if err != nil {
				return Located{}, err
			}
			r, err := (storagestore.Repositories{}).ByID(rid)(q)
			if err != nil {
				return Located{}, err
			}
			if !r.Found {
				return Located{}, storage.ErrRepositoryNotFound
			}
			l.Places = append(l.Places, Place{Entry: eid, Path: x.Path, Repository: r.Repo})
		}
		return l, nil
	}
}

func parseID(s string) (id.ID, error) {
	v, err := id.Parse(s)
	if err != nil {
		return id.ID{}, fmt.Errorf("sidecar compose: bad identifier %q: %w", s, err)
	}
	return v, nil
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
