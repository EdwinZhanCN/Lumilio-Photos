package store

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/meaning"
	"lumilio.dev/server/internal/species"
)

// Divided is a map that has regions to name.
type Divided struct {
	Owner owner.UserID
	// With is what they were named with, "" for not at all.
	With string
}

// Divided lists the maps of a space that have regions.
func (Maps) Divided(space int64) db.Read[[]Divided] {
	return func(q db.Query) ([]Divided, error) {
		rows, err := dividedMaps(q, dividedMapsParams{SpaceID: space})
		if err != nil {
			return nil, fmt.Errorf("read maps with regions: %w", err)
		}
		out := make([]Divided, len(rows))
		for i, r := range rows {
			out[i].Owner = owner.UserID(r.OwnerID)
			if r.NamedWith != nil {
				out[i].With = *r.NamedWith
			}
		}
		return out, nil
	}
}

// Subjects is a map's regions as they are named.
type Subjects struct {
	Revision int64
	Areas    []meaning.Area
	// Shown is how many pictures of each deepest region can be seen.
	Shown map[id.ID]int
}

// Subjects reads the owner's regions as they are named.
func (m Maps) Subjects(user owner.UserID) db.Read[Subjects] {
	return func(q db.Query) (Subjects, error) {
		h, err := head(q, user)
		if err != nil || h == nil {
			return Subjects{}, err
		}
		s := Subjects{Revision: h.Revision, Shown: map[id.ID]int{}}
		if s.Areas, err = m.Regions(user)(q); err != nil {
			return s, err
		}
		own := int64(user)
		centroids, err := ownerCentroids(q, ownerCentroidsParams{OwnerID: own})
		if err != nil {
			return s, fmt.Errorf("read centroids: %w", err)
		}
		at := make(map[string][]float32, len(centroids))
		for _, c := range centroids {
			at[c.RegionID] = c.Centroid
		}
		for i := range s.Areas {
			s.Areas[i].Centroid = at[s.Areas[i].ID.String()]
		}
		shown, err := shownByRegion(q, shownByRegionParams{OwnerID: own})
		if err != nil {
			return s, fmt.Errorf("count shown assets: %w", err)
		}
		for _, r := range shown {
			region, err := optionalID(r.RegionID)
			if err != nil {
				return s, err
			}
			s.Shown[region] = int(r.Shown)
		}
		return s, nil
	}
}

// Kinds are the kinds of terms Counted reads.
var Kinds = []meaning.Kind{meaning.KindTag, meaning.KindAlbum, meaning.KindPerson, meaning.KindPlace, meaning.KindSpecies}

// Counted reads on how many shown pictures of each deepest region the terms of a
// kind are.
func (Maps) Counted(user owner.UserID, kind meaning.Kind) db.Read[[]meaning.Counted] {
	return func(q db.Query) ([]meaning.Counted, error) {
		own := int64(user)
		var out []meaning.Counted
		var failed error
		add := func(region, term *string, assets int64) {
			if term == nil || *term == "" {
				return
			}
			r, err := optionalID(region)
			failed = errors.Join(failed, err)
			out = append(out, meaning.Counted{Region: r, Term: meaning.Term{Kind: kind, Text: *term}, Assets: int(assets)})
		}
		var err error
		switch kind {
		case meaning.KindTag:
			var rows []tagsByRegionRow
			rows, err = tagsByRegion(q, tagsByRegionParams{OwnerID: own})
			for _, r := range rows {
				add(r.RegionID, &r.Term, r.Assets)
			}
		case meaning.KindAlbum:
			var rows []albumsByRegionRow
			rows, err = albumsByRegion(q, albumsByRegionParams{OwnerID: own})
			for _, r := range rows {
				add(r.RegionID, &r.Term, r.Assets)
			}
		case meaning.KindPerson:
			var rows []peopleByRegionRow
			rows, err = peopleByRegion(q, peopleByRegionParams{OwnerID: own})
			for _, r := range rows {
				add(r.RegionID, r.Term, r.Assets)
			}
		case meaning.KindPlace:
			var rows []placesByRegionRow
			rows, err = placesByRegion(q, placesByRegionParams{OwnerID: own})
			for _, r := range rows {
				add(r.RegionID, r.Term, r.Assets)
			}
		case meaning.KindSpecies:
			var rows []speciesByRegionRow
			rows, err = speciesByRegion(q, speciesByRegionParams{OwnerID: own})
			for _, r := range rows {
				name := species.DisplayName(r.Term)
				add(r.RegionID, &name, r.Assets)
			}
		case meaning.KindNone, meaning.KindConcept:
		}
		if err = errors.Join(err, failed); err != nil {
			return nil, fmt.Errorf("count %s terms: %w", kind, err)
		}
		return out, nil
	}
}

// Naming is what the regions of a map came to.
type Naming struct {
	// Revision is the one that was named, and Before its regions as they were.
	Revision int64
	Before   []meaning.Area
	// With is what they were named with.
	With string
	// Joined are the regions that became part of others, in order, and Left those
	// that are left, with their new mean vectors and sizes.
	Joined []meaning.Joined
	Left   []meaning.Area
}

// SaveNames gives a map's regions their names, and remembers what they were named
// with. When something changed the map has a new revision: a client reads it
// anew. A map that is at another revision, or whose regions were corrected
// meanwhile, is ErrStale, and nothing is written.
func (Maps) SaveNames(user owner.UserID, n Naming) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		var none struct{}
		own := int64(user)
		h, err := head(tx, user)
		if err != nil {
			return none, err
		}
		if h == nil || h.Revision != n.Revision {
			return none, ErrStale
		}
		rows, err := ownerRegions(tx, ownerRegionsParams{OwnerID: own})
		if err != nil {
			return none, fmt.Errorf("read the map's regions: %w", err)
		}
		if changed, err := corrected(rows, n.Before); err != nil {
			return none, err
		} else if changed {
			return none, ErrStale
		}
		var changed int64
		now := make(map[id.ID]meaning.Area, len(rows))
		for _, r := range rows {
			a, err := area(r)
			if err != nil {
				return none, err
			}
			now[a.ID] = a
		}
		for _, j := range n.Joined {
			changed = 1
			a, b := now[j.Into], now[j.Gone]
			a.Min = meaning.Point{X: min(a.Min.X, b.Min.X), Y: min(a.Min.Y, b.Min.Y)}
			a.Max = meaning.Point{X: max(a.Max.X, b.Max.X), Y: max(a.Max.Y, b.Max.Y)}
			now[j.Into] = a
			into, gone := j.Into.String(), j.Gone.String()
			if err := moveInside(tx, moveInsideParams{IntoID: &into, OwnerID: own, GoneID: &gone}); err != nil {
				return none, fmt.Errorf("move the regions inside one: %w", err)
			}
			if err := movePoints(tx, movePointsParams{IntoID: &into, OwnerID: own, GoneID: &gone}); err != nil {
				return none, fmt.Errorf("move a region's points: %w", err)
			}
			if err := dropRegion(tx, dropRegionParams{RegionID: gone}); err != nil {
				return none, fmt.Errorf("drop region: %w", err)
			}
		}
		for _, l := range n.Left {
			a := now[l.ID]
			if l.Size != a.Size {
				a.Centroid, a.Size, a.Parent = l.Centroid, l.Size, l.Parent
				if err := saveArea(tx, own, a); err != nil {
					return none, err
				}
			}
			if l.Title == a.Title {
				continue
			}
			changed = 1
			if err := nameRegion(tx, nameRegionParams{
				OwnerID: own, RegionID: a.ID.String(), NameKind: string(l.Title.Kind), NameKey: l.Title.Key, NameSecond: l.Title.Second,
			}); err != nil {
				return none, fmt.Errorf("name region: %w", err)
			}
		}
		if err := saveNamedWith(tx, saveNamedWithParams{OwnerID: own, NamedWith: &n.With, Revision: changed}); err != nil {
			return none, fmt.Errorf("save what the map was named with: %w", err)
		}
		return none, nil
	}
}

// Word is a concept's vector in a space.
type Word struct {
	Slug, Digest string
	Vector       []float32
}

// Words reads the concepts learned in a space.
func (Maps) Words(space int64) db.Read[[]Word] {
	return func(q db.Query) ([]Word, error) {
		rows, err := learnedWords(q, learnedWordsParams{SpaceID: space})
		if err != nil {
			return nil, fmt.Errorf("read the vocabulary's vectors: %w", err)
		}
		out := make([]Word, len(rows))
		for i, r := range rows {
			out[i] = Word{r.Slug, r.Digest, r.Vector}
		}
		return out, nil
	}
}

// SaveWords keeps concepts learned in a space.
func (Maps) SaveWords(space int64, learned []Word) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		for _, w := range learned {
			if err := saveWord(tx, saveWordParams{SpaceID: space, Slug: w.Slug, Digest: w.Digest, Vector: w.Vector}); err != nil {
				return struct{}{}, fmt.Errorf("save a concept's vector: %w", err)
			}
		}
		return struct{}{}, nil
	}
}
