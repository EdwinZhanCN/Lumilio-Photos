package ops

import (
	"errors"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/meaning"
	"lumilio.dev/server/internal/meaning/store"
	"lumilio.dev/server/internal/search"
)

// Reads is what the read routes ask for, each in one snapshot of the request's
// own reader.
type Reads struct{}

// Map is a whole map: what it shows and its regions.
type Map struct {
	store.Shown
	Areas []meaning.Area
}

// Map reads the owner's map.
func (Reads) Map(r *catalog.Reader, dl wait.Deadline, user owner.UserID) (Map, error) {
	return catalog.View(r, dl, func(q db.Query) (Map, error) {
		var m Map
		var err error
		if m.Shown, err = maps.Shown(user)(q); err != nil || m.Head == nil {
			return m, err
		}
		m.Areas, err = maps.Regions(user)(q)
		return m, err
	})
}

// Arrivals reads what joined a revision of the owner's map after a seq.
func (Reads) Arrivals(r *catalog.Reader, dl wait.Deadline, user owner.UserID, revision, after int64) (store.Shown, error) {
	return catalog.View(r, dl, maps.Arrivals(user, revision, after))
}

// Unread reads the first of the owner's pictures that are not read yet.
func (Reads) Unread(r *catalog.Reader, dl wait.Deadline, user owner.UserID, limit int) (store.Unread, error) {
	return catalog.View(r, dl, maps.Unread(user, limit))
}

// Detail is one picture: what was found in it and the pictures it sits beside.
type Detail struct {
	meaning.Found
	Beside []meaning.Named
}

// Detail reads one picture of the owner.
func (Reads) Detail(r *catalog.Reader, dl wait.Deadline, user owner.UserID, asset id.ID) (Detail, error) {
	return catalog.View(r, dl, func(q db.Query) (Detail, error) {
		var d Detail
		var err error
		if d.Found, err = maps.Found(user, asset)(q); err != nil {
			return d, err
		}
		own, err := embeddings.Query(owner.Of(user), asset)(q)
		if errors.Is(err, search.ErrEmbeddingMissing) {
			return d, nil
		}
		if err != nil {
			return d, err
		}
		hits, err := nearest(user, own.Space, own.Vector, neighbourhood)(q)
		if err != nil {
			return d, err
		}
		var assets []id.ID
		for _, c := range pictures(hits, asset) {
			assets = append(assets, c.Asset)
		}
		named, err := maps.Named(user, assets)(q)
		d.Beside = named[:min(len(named), Neighbours)]
		return d, err
	})
}
