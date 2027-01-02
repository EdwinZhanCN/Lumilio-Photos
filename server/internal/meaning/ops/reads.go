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
	searchstore "lumilio.dev/server/internal/search/store"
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

// Around reads the regions a picture of the owner is in, the outermost first.
func (Reads) Around(r *catalog.Reader, dl wait.Deadline, user owner.UserID, asset id.ID) ([]meaning.Area, error) {
	return catalog.View(r, dl, maps.Around(user, asset))
}

// widest is the most vectors a picture's neighbours are looked for among.
const widest = neighbourhood * 64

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
		// A video beside the picture takes a place for each of its frames, so the
		// read widens until enough pictures are named or there are no more.
		for limit := neighbourhood; ; limit *= 8 {
			hits, err := embeddings.Nearest(owner.Of(user), searchstore.NearestQuery{Space: own.Space, Vector: own.Vector, Limit: limit})(q)
			if err != nil {
				return d, err
			}
			var assets []id.ID
			for _, c := range pictures(hits, asset) {
				assets = append(assets, c.Asset)
			}
			named, err := maps.Named(user, assets)(q)
			if err != nil {
				return d, err
			}
			d.Beside = named[:min(len(named), Neighbours)]
			if len(d.Beside) == Neighbours || len(hits) < limit || limit >= widest {
				return d, nil
			}
		}
	})
}
