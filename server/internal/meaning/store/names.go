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

// Unnamed is a map whose regions are not named with the vocabulary on hand.
type Unnamed struct {
	Owner owner.UserID
	// With is what they were named with, "" for not at all.
	With string
}

// Unnamed lists the maps of a space that are not named with the vocabulary of a
// digest. A map without regions has nothing to name.
func (Maps) Unnamed(space int64, digest string) db.Read[[]Unnamed] {
	return func(q db.Query) ([]Unnamed, error) {
		rows, err := unnamedMaps(q, unnamedMapsParams{SpaceID: space, NamedWith: &digest})
		if err != nil {
			return nil, fmt.Errorf("read maps to name: %w", err)
		}
		out := make([]Unnamed, len(rows))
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
	// Shown is how many pictures of each deepest region can be seen and Counted
	// on how many of them each term is.
	Shown   map[id.ID]int
	Counted []meaning.Counted
}

// Subjects reads what the owner's regions are named by.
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
		return s, s.count(q, own)
	}
}

// count reads on how many pictures each term is. Two kinds of the person's own
// words that read the same, such as an album and a tag, are two counts of one
// term, of which the larger holds.
func (s *Subjects) count(q db.Query, own int64) error {
	type key struct {
		region id.ID
		term   meaning.Term
	}
	counts := map[key]int{}
	var order []key
	add := func(kind meaning.Kind, region, term *string, assets int64) error {
		if term == nil || *term == "" {
			return nil
		}
		r, err := optionalID(region)
		if err != nil {
			return err
		}
		k := key{r, meaning.Term{Kind: kind, Text: *term}}
		if _, ok := counts[k]; !ok {
			order = append(order, k)
		}
		counts[k] = max(counts[k], int(assets))
		return nil
	}
	tags, err := tagsByRegion(q, tagsByRegionParams{OwnerID: own})
	for _, r := range tags {
		err = errors.Join(err, add(meaning.KindOwn, r.RegionID, &r.Term, r.Assets))
	}
	albums, failed := albumsByRegion(q, albumsByRegionParams{OwnerID: own})
	for _, r := range albums {
		err = errors.Join(err, add(meaning.KindOwn, r.RegionID, &r.Term, r.Assets))
	}
	err = errors.Join(err, failed)
	people, failed := peopleByRegion(q, peopleByRegionParams{OwnerID: own})
	for _, r := range people {
		err = errors.Join(err, add(meaning.KindOwn, r.RegionID, r.Term, r.Assets))
	}
	err = errors.Join(err, failed)
	places, failed := placesByRegion(q, placesByRegionParams{OwnerID: own})
	for _, r := range places {
		err = errors.Join(err, add(meaning.KindOwn, r.RegionID, r.Term, r.Assets))
	}
	err = errors.Join(err, failed)
	recognized, failed := speciesByRegion(q, speciesByRegionParams{OwnerID: own})
	for _, r := range recognized {
		name := species.DisplayName(r.Term)
		err = errors.Join(err, add(meaning.KindSpecies, r.RegionID, &name, r.Assets))
	}
	if err = errors.Join(err, failed); err != nil {
		return fmt.Errorf("count terms: %w", err)
	}
	s.Counted = make([]meaning.Counted, len(order))
	for i, k := range order {
		s.Counted[i] = meaning.Counted{Region: k.region, Term: k.term, Assets: counts[k]}
	}
	return nil
}

// SaveNames gives the regions of a revision their names, and remembers what they
// were named with. When a name changed the map has a new revision: a client reads
// it anew. A map that is at another revision is ErrStale, and nothing is written.
func (Maps) SaveNames(user owner.UserID, revision int64, with string, names map[id.ID]meaning.Title) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		var none struct{}
		h, err := head(tx, user)
		if err != nil {
			return none, err
		}
		if h == nil || h.Revision != revision {
			return none, ErrStale
		}
		rows, err := ownerRegions(tx, ownerRegionsParams{OwnerID: int64(user)})
		if err != nil {
			return none, fmt.Errorf("read the map's regions: %w", err)
		}
		var changed int64
		for _, r := range rows {
			a, err := area(r)
			if err != nil {
				return none, err
			}
			t := names[a.ID]
			if t == a.Title {
				continue
			}
			changed = 1
			if err := nameRegion(tx, nameRegionParams{
				OwnerID: int64(user), RegionID: r.RegionID, NameKind: string(t.Kind), NameKey: t.Key, NameSecond: t.Second,
			}); err != nil {
				return none, fmt.Errorf("name region: %w", err)
			}
		}
		if err := namedMap(tx, namedMapParams{OwnerID: int64(user), NamedWith: &with, Revision: changed}); err != nil {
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
