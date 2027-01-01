package meaning

import (
	"fmt"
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
	return Learned{Concept: words.Concept{Slug: slug, Family: family}, Vector: axes(set)}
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
	if got, want := keys(Name(all, wholeOf(all...), few)), []string{"seaside", "food", "", "beaches", "waves"}; !slices.Equal(got, want) {
		t.Errorf("names %q, want %q", got, want)
	}
	// Nothing to compare with, nothing to say.
	if got := Name(all[:1], wholeOf(all[0]), few); got[0].Title != (Title{}) {
		t.Errorf("an only region is %+v", got[0])
	}
	if got := keys(Name(all, wholeOf(all...), nil)); !slices.Equal(got, make([]string, 5)) {
		t.Errorf("names without a vocabulary: %q", got)
	}
}

// Two concepts of one family that are as good give the family's name; two of
// different families give none.
func TestNameNeedsALead(t *testing.T) {
	one := subject(1, 1, id.Nth(9), map[int]float32{0: 0.2})
	two := subject(2, 1, id.Nth(9), map[int]float32{3: 0.2, 5: 0.2})
	parent := subject(9, 0, id.ID{}, map[int]float32{})
	got := Name([]Subject{parent, one, two}, wholeOf(parent), few)
	if got[1].Title.Key != "seaside" || got[2].Title.Kind != KindNone || got[2].Margin > minMargin || got[2].Rival == "" {
		t.Errorf("names %+v", got[1:])
	}
}

func TestNameByTerms(t *testing.T) {
	kyoto, magpie := Term{KindOwn, "Kyoto"}, Term{KindSpecies, "Eurasian magpie"}
	a, b, c := subject(1, 0, id.ID{}, map[int]float32{0: 0.2}), subject(2, 0, id.ID{}, map[int]float32{3: 0.2}), subject(3, 0, id.ID{}, map[int]float32{5: 0.2})
	a.Terms = map[Term]int{kyoto: 70, magpie: 90}
	b.Terms = map[Term]int{magpie: 10, {KindOwn, "Favourites"}: 80}
	c.Terms = map[Term]int{{KindOwn, "Favourites"}: 80, {KindOwn, "Trip"}: 30}
	// The person's word comes before the species, and both before the vocabulary;
	// a word that is everywhere, or on a few pictures, is no name.
	if got, want := keys(Name([]Subject{a, b, c}, wholeOf(a, b, c), few)), []string{"Kyoto", "food", "city-at-night"}; !slices.Equal(got, want) {
		t.Errorf("names %q, want %q", got, want)
	}
	delete(a.Terms, kyoto)
	if got := Name([]Subject{a, b, c}, wholeOf(a, b, c), few); got[0].Title != (Title{Kind: KindSpecies, Key: "Eurasian magpie"}) {
		t.Errorf("named %+v", got[0].Title)
	}
	// What a child shares with its siblings does not tell it from them.
	child, other := subject(4, 1, a.ID, map[int]float32{0: 0.1}), subject(5, 1, a.ID, map[int]float32{0: 0.1})
	child.Shown, child.Terms, other.Shown, other.Terms = 50, map[Term]int{magpie: 45, {KindOwn, "Nest"}: 40}, 50, map[Term]int{magpie: 45}
	a.Terms[Term{KindOwn, "Nest"}] = 40
	if got := Name([]Subject{a, b, c, child, other}, wholeOf(a, b, c), few); got[3].Title.Key != "Nest" || got[4].Title.Kind != KindNone {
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
		{"far under it", map[int]float32{0: 0.01}, Title{Kind: KindConcept, Key: "seaside"}, ""},
		{"a concept that is gone", map[int]float32{0: 0.1}, Title{Kind: KindConcept, Key: "gone"}, "seaside"},
		{"a word nobody uses any more", map[int]float32{0: 0.1}, Title{Kind: KindOwn, Key: "Trip"}, "seaside"},
	} {
		s := subject(1, 0, id.ID{}, c.at)
		s.Old = c.old
		if got := keys(Name([]Subject{s, food}, wholeOf(s, food), few))[0]; got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	trip, album := Term{KindOwn, "Trip"}, Term{KindOwn, "Album"}
	s := subject(1, 0, id.ID{}, map[int]float32{})
	s.Terms, s.Old = map[Term]int{trip: 45, album: 55}, Title{Kind: KindOwn, Key: "Trip"}
	if got := keys(Name([]Subject{s, food}, wholeOf(s, food), nil))[0]; got != "Trip" {
		t.Errorf("a term a little under the threshold lost to %q", got)
	}
	s.Terms[album] = 90
	if got := keys(Name([]Subject{s, food}, wholeOf(s, food), nil))[0]; got != "Album" {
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
	got := keys(Name([]Subject{day, night, other, rest}, wholeOf(day, night, other, rest), few))
	if want := []string{"seaside", "seaside · city-at-night", "", "food"}; !slices.Equal(got, want) {
		t.Errorf("names %q, want %q", got, want)
	}
}

func TestSubjectsOf(t *testing.T) {
	top, child, deep := id.Nth(1), id.Nth(2), id.Nth(3)
	tag := Term{KindOwn, "Trip"}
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

// Siblings that are one thing to the vocabulary become one region, which keeps
// what was inside them.
func TestMerge(t *testing.T) {
	seq := func(from, to int) (out []int) {
		for i := from; i < to; i++ {
			out = append(out, i)
		}
		return out
	}
	// Seven top-level clusters of ten pictures: two of the sea side by side, one
	// of it farther off than food is.
	at := []map[int]float32{{0: 0.3, 9: 0.02}, {0: 0.3, 10: 0.02}, {3: 0.3}, {5: 0.3}, {11: 0.3}, {12: 0.3}, {13: 0.3}}
	var vectors [][]float32
	for _, c := range at {
		for range 10 {
			vectors = append(vectors, axes(c))
		}
	}
	basis := Basis{Mean: make([]float32, 16)}
	for i := range 16 {
		basis.Axes = append(basis.Axes, axes(map[int]float32{i: 1}))
	}
	var regions []Region
	for i := range at {
		regions = append(regions, Region{Parent: -1, Members: seq(i*10, i*10+10)})
	}
	regions = append(regions, Region{Parent: 1, Level: 1, Members: seq(10, 15)}, Region{Parent: 1, Level: 1, Members: seq(15, 20)},
		Region{Parent: 2, Level: 1, Members: seq(20, 25)}, Region{Parent: 2, Level: 1, Members: seq(25, 30)})
	got := Merge(slices.Clone(regions), basis, vectors, few)
	var shape []string
	for _, r := range got {
		shape = append(shape, fmt.Sprintf("%d/%d:%d-%d", r.Parent, r.Level, r.Members[0], r.Members[len(r.Members)-1]))
	}
	want := []string{"-1/0:0-19", "-1/0:20-29", "-1/0:30-39", "-1/0:40-49", "-1/0:50-59", "-1/0:60-69", "0/1:10-14", "0/1:15-19", "1/1:20-24", "1/1:25-29"}
	if !slices.Equal(shape, want) {
		t.Errorf("regions %q, want %q", shape, want)
	}
	// Without a vocabulary nothing is known to be the same.
	if got := Merge(slices.Clone(regions), basis, vectors, nil); len(got) != len(regions) {
		t.Errorf("%d regions of %d", len(got), len(regions))
	}
}

// Two halves that are the same thing leave their parent undivided, with what was
// inside them one level up.
func TestJoinBothHalves(t *testing.T) {
	regions := []Region{
		{Parent: -1, Members: []int{0, 1, 2, 3}},
		{Parent: 0, Level: 1, Members: []int{0, 1}}, {Parent: 0, Level: 1, Members: []int{2, 3}},
		{Parent: 1, Level: 2, Members: []int{0}}, {Parent: 2, Level: 2, Members: []int{3}},
	}
	got := join(regions, 1, 2)
	if len(got) != 3 || got[1].Parent != 0 || got[1].Level != 1 || got[2].Parent != 0 || got[2].Level != 1 || got[2].Members[0] != 3 {
		t.Errorf("regions %+v", got)
	}
}
