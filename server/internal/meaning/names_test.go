package meaning

import (
	"slices"
	"testing"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/meaning/words"
)

// axes is a vector with some of its dimensions set.
func axes(set map[int]float32) []float32 {
	v := make([]float32, 16)
	for i, x := range set {
		v[i] = x
	}
	return v
}

func know(slug, family string, set map[int]float32) Learned {
	return Learned{Concept: words.Concept{Slug: slug, Family: family, En: slug}, Vector: axes(set)}
}

// The vocabulary of these tests: each concept is a direction of its own; the
// children of the seaside are also a little of it.
var few = []Learned{
	know("seaside", "seaside", map[int]float32{0: 1}),
	know("beaches", "seaside", map[int]float32{0: 0.9, 1: 0.4}),
	know("waves", "seaside", map[int]float32{0: 0.9, 2: 0.4}),
	know("food", "food", map[int]float32{3: 1}),
	know("noodles", "food", map[int]float32{3: 0.9, 4: 0.4}),
	know("city-at-night", "city-at-night", map[int]float32{5: 1}),
	know("anything", "anything", map[int]float32{0: 0.3, 3: 0.3, 5: 0.3, 7: 0.3}),
}

func subject(n uint64, level int, parent id.ID, centre map[int]float32) Subject {
	return Subject{ID: id.Nth(n), Parent: parent, Level: level, Centre: axes(centre), Size: 100, Shown: 100, Terms: map[Term]int{}}
}

// told is the verdicts of Name on subjects of which none become one.
func told(subjects []Subject, all Subject, vocabulary []Learned) []Verdict {
	_, verdicts, _ := Name(subjects, all, vocabulary)
	return verdicts
}

func keys(verdicts []Verdict) []string {
	var out []string
	for _, v := range verdicts {
		name := v.Title.Key
		if v.Title.Second != "" {
			name += " · " + v.Title.Second
		}
		out = append(out, name)
	}
	return out
}

func wholeOf(subjects ...Subject) Subject {
	all := Subject{Terms: map[Term]int{}}
	for _, s := range subjects {
		if s.Level == 0 {
			all.Shown += s.Shown
			for t, n := range s.Terms {
				all.Terms[t] += n
			}
		}
	}
	return all
}

func TestNameByConcept(t *testing.T) {
	none := id.ID{}
	sea, food, dull := subject(1, 0, none, map[int]float32{0: 0.2, 9: 0.5}), subject(2, 0, none, map[int]float32{3: 0.2, 9: 0.5}), subject(3, 0, none, map[int]float32{9: 0.5, 10: 0.3})
	beach := subject(4, 1, sea.ID, map[int]float32{0: 0.2, 1: 0.2})
	waves := subject(5, 1, sea.ID, map[int]float32{0: 0.2, 2: 0.2})
	all := []Subject{sea, food, dull, beach, waves}
	// A top-level region has a broad name, though "beaches" is nearly as near;
	// what the whole collection has (9) is nobody's name, and what the vocabulary
	// does not know (10) gives none.
	if got, want := keys(told(all, wholeOf(all...), few)), []string{"seaside", "food", "", "beaches", "waves"}; !slices.Equal(got, want) {
		t.Errorf("names %q, want %q", got, want)
	}
	// Nothing to compare with, nothing to say.
	if got := told(all[:1], wholeOf(all[0]), few); got[0].Title != (Title{}) {
		t.Errorf("an only region is %+v", got[0])
	}
	if got := keys(told(all, wholeOf(all...), nil)); !slices.Equal(got, make([]string, 5)) {
		t.Errorf("names without a vocabulary: %q", got)
	}
}

// Two concepts of one family that are as good give the family's name; two of
// different families give none.
func TestNameNeedsALead(t *testing.T) {
	one := subject(1, 1, id.Nth(9), map[int]float32{0: 0.2})
	two := subject(2, 1, id.Nth(9), map[int]float32{3: 0.2, 5: 0.2})
	parent := subject(9, 0, id.ID{}, map[int]float32{})
	got := told([]Subject{parent, one, two}, wholeOf(parent), few)
	if got[1].Title.Key != "seaside" || got[2].Title.Kind != KindNone || got[2].Margin > minMargin || got[2].Rival == "" {
		t.Errorf("names %+v", got[1:])
	}
}

func TestNameByTerms(t *testing.T) {
	kyoto, magpie := Term{KindTag, "Kyoto"}, Term{KindSpecies, "Eurasian magpie"}
	a, b, c := subject(1, 0, id.ID{}, map[int]float32{0: 0.2}), subject(2, 0, id.ID{}, map[int]float32{3: 0.2}), subject(3, 0, id.ID{}, map[int]float32{5: 0.2})
	a.Terms = map[Term]int{kyoto: 70, magpie: 90}
	b.Terms = map[Term]int{magpie: 10, {KindTag, "Favourites"}: 80}
	c.Terms = map[Term]int{{KindTag, "Favourites"}: 80, {KindTag, "Trip"}: 30}
	// The person's word comes before the species, and both before the vocabulary;
	// a word that is everywhere, or on a few pictures, is no name.
	if got, want := keys(told([]Subject{a, b, c}, wholeOf(a, b, c), few)), []string{"Kyoto", "food", "city-at-night"}; !slices.Equal(got, want) {
		t.Errorf("names %q, want %q", got, want)
	}
	delete(a.Terms, kyoto)
	if got := told([]Subject{a, b, c}, wholeOf(a, b, c), few); got[0].Title != (Title{Kind: KindSpecies, Key: "Eurasian magpie"}) {
		t.Errorf("named %+v", got[0].Title)
	}
	// What a child shares with its siblings does not tell it from them.
	child, other := subject(4, 1, a.ID, map[int]float32{0: 0.1}), subject(5, 1, a.ID, map[int]float32{0: 0.1})
	child.Shown, child.Terms, other.Shown, other.Terms = 50, map[Term]int{magpie: 45, {KindTag, "Nest"}: 40}, 50, map[Term]int{magpie: 45}
	a.Terms[Term{KindTag, "Nest"}] = 40
	if got := told([]Subject{a, b, c, child, other}, wholeOf(a, b, c), few); got[3].Title.Key != "Nest" || got[4].Title.Kind != KindNone {
		t.Errorf("children %+v, %+v", got[3].Title, got[4].Title)
	}
}

// A name changes only when the new one wins by a margin.
func TestNamesHoldStill(t *testing.T) {
	food := subject(2, 0, id.ID{}, map[int]float32{9: 0.2})
	for _, c := range []struct {
		name string
		at   map[int]float32
		old  Title
		want string
	}{
		{"a close call", map[int]float32{0: 0.1, 5: 0.106}, Title{Kind: KindConcept, Key: "seaside"}, "seaside"},
		{"a close call before any name", map[int]float32{0: 0.1, 5: 0.106}, Title{}, "city-at-night"},
		{"a clear win", map[int]float32{0: 0.1, 5: 0.15}, Title{Kind: KindConcept, Key: "seaside"}, "city-at-night"},
		{"a little under the threshold", map[int]float32{0: 0.026}, Title{Kind: KindConcept, Key: "seaside"}, "seaside"},
		{"two better ones that tie", map[int]float32{0: 0.03, 3: 0.3, 5: 0.3}, Title{Kind: KindConcept, Key: "seaside"}, ""},
		{"far under it", map[int]float32{0: 0.01}, Title{Kind: KindConcept, Key: "seaside"}, ""},
		{"a concept that is gone", map[int]float32{0: 0.1}, Title{Kind: KindConcept, Key: "gone"}, "seaside"},
		{"a word nobody uses any more", map[int]float32{0: 0.1}, Title{Kind: KindTag, Key: "Trip"}, "seaside"},
	} {
		s := subject(1, 0, id.ID{}, c.at)
		s.Old = c.old
		if got := keys(told([]Subject{s, food}, wholeOf(s, food), few))[0]; got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	trip, album := Term{KindTag, "Trip"}, Term{KindTag, "Album"}
	s := subject(1, 0, id.ID{}, map[int]float32{})
	s.Terms, s.Old = map[Term]int{trip: 45, album: 55}, Title{Kind: KindTag, Key: "Trip"}
	if got := keys(told([]Subject{s, food}, wholeOf(s, food), nil))[0]; got != "Trip" {
		t.Errorf("a term a little under the threshold lost to %q", got)
	}
	s.Terms[album] = 90
	if got := keys(told([]Subject{s, food}, wholeOf(s, food), nil))[0]; got != "Album" {
		t.Errorf("a term that wins clearly lost to %q", got)
	}
}

// Regions of one name get a second term by what sets them apart; of those that
// have none, one keeps the name.
func TestSameNames(t *testing.T) {
	day := subject(1, 0, id.ID{}, map[int]float32{0: 0.3, 9: 0.1})
	night := subject(2, 0, id.ID{}, map[int]float32{0: 0.3, 5: 0.1})
	other := subject(3, 0, id.ID{}, map[int]float32{0: 0.3, 10: 0.1})
	rest := subject(4, 0, id.ID{}, map[int]float32{3: 0.3})
	rest.Size, day.Size = 1000, 200
	got := keys(told([]Subject{day, night, other, rest}, wholeOf(day, night, other, rest), few))
	if want := []string{"seaside", "seaside · city-at-night", "", "food"}; !slices.Equal(got, want) {
		t.Errorf("names %q, want %q", got, want)
	}
}

func TestSubjectsOf(t *testing.T) {
	top, child, deep := id.Nth(1), id.Nth(2), id.Nth(3)
	tag := Term{KindTag, "Trip"}
	subjects, all := SubjectsOf(
		[]Area{{ID: top}, {ID: child, Parent: top, Level: 1}, {ID: deep, Parent: child, Level: 2}},
		map[id.ID]int{{}: 5, top: 1, deep: 10},
		[]Counted{{deep, tag, 4}, {top, tag, 1}, {id.ID{}, tag, 2}},
	)
	for i, want := range []int{11, 10, 10} {
		if subjects[i].Shown != want {
			t.Errorf("region %d shows %d, want %d", i, subjects[i].Shown, want)
		}
	}
	if subjects[0].Terms[tag] != 5 || subjects[2].Terms[tag] != 4 || all.Shown != 16 || all.Terms[tag] != 7 {
		t.Errorf("terms %v, all %+v", subjects, all)
	}
}

// Siblings of one name that lie side by side become one region, with what was
// inside them.
func TestNameJoinsTwins(t *testing.T) {
	make7 := func() []Subject {
		out := []Subject{
			subject(1, 0, id.ID{}, map[int]float32{0: 0.3, 9: 0.02}), subject(2, 0, id.ID{}, map[int]float32{0: 0.3, 10: 0.02}),
			subject(3, 0, id.ID{}, map[int]float32{3: 0.3}), subject(4, 0, id.ID{}, map[int]float32{5: 0.3}),
			subject(5, 0, id.ID{}, map[int]float32{11: 0.3}), subject(6, 0, id.ID{}, map[int]float32{12: 0.3}),
			subject(7, 1, id.Nth(1), map[int]float32{0: 0.3, 1: 0.3}), subject(8, 1, id.Nth(1), map[int]float32{0: 0.3, 2: 0.3}),
		}
		out[1].Size, out[1].Shown = 300, 300
		return out
	}
	all := Subject{Shown: 800, Terms: map[Term]int{}}
	left, verdicts, joined := Name(make7(), all, few)
	if !slices.Equal(joined, []Joined{{Gone: id.Nth(1), Into: id.Nth(2)}}) || len(left) != 7 {
		t.Fatalf("joined %v, %d left", joined, len(left))
	}
	if sea := left[0]; sea.ID != id.Nth(2) || sea.Size != 400 || sea.Shown != 400 || sea.Centre[10] != 0.015 || verdicts[0].Title.Key != "seaside" {
		t.Errorf("the sea is %+v, %+v", sea, verdicts[0].Title)
	}
	if left[5].Parent != id.Nth(2) || left[6].Parent != id.Nth(2) || verdicts[5].Title.Key != "beaches" {
		t.Errorf("inside it %+v, %+v", left[5], verdicts[5])
	}

	for name, change := range map[string]func(s []Subject, all *Subject) []Subject{
		"one the person corrected": func(s []Subject, _ *Subject) []Subject { s[0].Corrected = true; return s },
		"two trips": func(s []Subject, all *Subject) []Subject {
			for i, trip := range []Term{{KindAlbum, "Thailand"}, {KindAlbum, "Hawaii"}} {
				s[i].Terms[trip] = s[i].Shown
				all.Terms[trip] = s[i].Shown
			}
			return s
		},
		"the fewest there are": func(s []Subject, _ *Subject) []Subject { return append(s[:4:4], s[6:]...) },
	} {
		all := Subject{Shown: 800, Terms: map[Term]int{}}
		if _, _, joined := Name(change(make7(), &all), all, few); joined != nil {
			t.Errorf("%s: joined %v", name, joined)
		}
	}
	if _, _, joined := Name(make7(), all, nil); joined != nil {
		t.Errorf("joined %v without a vocabulary", joined)
	}
}

// While the vocabulary is not at hand a concept's name stays, unless a word of
// the person's own takes its place.
func TestNamesWaitForTheVocabulary(t *testing.T) {
	a, b := subject(1, 0, id.ID{}, map[int]float32{0: 0.3}), subject(2, 0, id.ID{}, map[int]float32{3: 0.3})
	a.Old, b.Old = Title{Kind: KindConcept, Key: "seaside", Second: "snow"}, Title{Kind: KindConcept, Key: "food"}
	b.Terms[Term{KindAlbum, "Dinners"}] = 90
	got := told([]Subject{a, b}, wholeOf(a, b), nil)
	if got[0].Title != a.Old || got[1].Title != (Title{Kind: KindAlbum, Key: "Dinners"}) {
		t.Errorf("names %+v, %+v", got[0].Title, got[1].Title)
	}
}

// An album that reads as a concept does is the same name.
func TestNamesAreComparedAsTheyRead(t *testing.T) {
	album, food, rest := subject(1, 0, id.ID{}, map[int]float32{0: 0.3}), subject(2, 0, id.ID{}, map[int]float32{3: 0.3}), subject(3, 0, id.ID{}, map[int]float32{9: 0.3})
	child, other := subject(4, 1, album.ID, map[int]float32{3: 0.3}), subject(5, 1, album.ID, map[int]float32{5: 0.3})
	album.Size = 200
	album.Terms[Term{KindAlbum, "Food"}] = 90
	got := keys(told([]Subject{album, food, rest, child, other}, wholeOf(album, food, rest), few))
	if want := []string{"Food · seaside", "food · noodles", "", "noodles", "city-at-night"}; !slices.Equal(got, want) {
		t.Errorf("names %q, want %q", got, want)
	}
}
