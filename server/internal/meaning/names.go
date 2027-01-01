package meaning

import (
	"math"
	"sort"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/meaning/words"
)

// The thresholds of a region's name. They were chosen on synthetic vectors and
// are not tuned on a real collection; the service logs what each name won by.
const (
	// A term the person or the species recognition gave names a region when it
	// is on most of its pictures and rare outside it.
	mostInside  = 0.5
	rareOutside = 0.15
	// A concept names a region when the region's pictures are nearer to it than
	// the pictures compared with by minScore (a difference of cosines), and
	// nearer than to any concept of another family by minMargin.
	minScore  = 0.03
	minMargin = 0.005
	// A name that was there stays while it holds keep of what it needed, unless
	// the new one wins by a margin: changeShare for terms, changeScore for
	// concepts.
	keep        = 0.8
	changeShare = 0.15
	changeScore = 0.01
)

// Kind is where a name comes from, in the order they are tried.
type Kind string

// The kinds: the person's own words, a recognized species, the vocabulary.
const (
	KindNone    Kind = ""
	KindOwn     Kind = "own"
	KindSpecies Kind = "species"
	KindConcept Kind = "concept"
)

// Title is the name the Server gives a region: the text of a term, or the slug of
// a concept. Second is the concept that tells it from another region of the same
// name, "" for none.
type Title struct {
	Kind   Kind
	Key    string
	Second string
}

// Term is something said of pictures: a tag, an album, a person, a place or a
// species.
type Term struct {
	Kind Kind
	Text string
}

// Subject is a region to be named, with what is known of its pictures.
type Subject struct {
	ID, Parent id.ID
	Level      int
	// Centre is the mean of its pictures' vectors and Size how many there were.
	Centre []float32
	Size   int
	// Shown is how many of its pictures can be seen and Terms on how many of
	// them each term is, those of its children included.
	Shown int
	Terms map[Term]int
	// Old is the name it has.
	Old Title
}

// Learned is a concept with its vector.
type Learned struct {
	words.Concept
	Vector []float32
}

// Verdict is why a region has its name, for the log the vocabulary is tuned by.
type Verdict struct {
	Title Title
	// Best is the concept that came first, whether or not it won, with its
	// score, its lead on the best concept of another family, and its score in
	// standard deviations of that concept's scores over the sibling regions.
	Best          string
	Score, Margin float64
	Z             float64
	Rival         string
}

// Name names regions, parents before their children, as they are compared: a
// top-level region with the rest of the collection (all is its terms), a child
// with its siblings. No name is better than a wrong one: a region that nothing
// tells apart has none.
func Name(subjects []Subject, all Subject, vocabulary []Learned) []Verdict {
	out := make([]Verdict, len(subjects))
	at := make(map[id.ID]int, len(subjects))
	groups := make(map[id.ID][]int)
	var parents []id.ID
	for i, s := range subjects {
		at[s.ID] = i
		if _, ok := groups[s.Parent]; !ok {
			parents = append(parents, s.Parent)
		}
		groups[s.Parent] = append(groups[s.Parent], i)
	}
	for _, parent := range parents {
		siblings := groups[parent]
		whole := all
		above := map[string]bool{}
		for p := parent; !p.IsZero(); p = subjects[at[p]].Parent {
			above[out[at[p]].Title.Key] = true
			if p == parent {
				whole = subjects[at[p]]
			}
		}
		scores := make([][]float64, len(siblings))
		for i := range siblings {
			scores[i] = score(subjects, siblings, i, vocabulary)
		}
		for i, s := range siblings {
			out[s] = judge(subjects[s], whole, scores, i, vocabulary, above)
		}
	}
	tellApart(subjects, out, vocabulary)
	return out
}

// score is how much nearer one of the siblings is to each concept than the
// others are, nil when there is nothing to compare.
func score(subjects []Subject, siblings []int, self int, vocabulary []Learned) []float64 {
	s := subjects[siblings[self]]
	rest := make([]float64, len(s.Centre))
	total := 0.0
	for i, o := range siblings {
		other := subjects[o]
		if i == self || len(other.Centre) != len(s.Centre) {
			continue
		}
		total += float64(other.Size)
		for j, x := range other.Centre {
			rest[j] += float64(x) * float64(other.Size)
		}
	}
	if total == 0 {
		return nil
	}
	for j := range rest {
		rest[j] = float64(s.Centre[j]) - rest[j]/total
	}
	return along(rest, vocabulary)
}

// along is how far a direction goes towards each concept.
func along(direction []float64, vocabulary []Learned) []float64 {
	out := make([]float64, len(vocabulary))
	for i, c := range vocabulary {
		if len(c.Vector) != len(direction) {
			continue
		}
		for j, x := range c.Vector {
			out[i] += direction[j] * float64(x)
		}
	}
	return out
}

func judge(s, whole Subject, scores [][]float64, self int, vocabulary []Learned, above map[string]bool) Verdict {
	v := concept(s.Level, scores[self], vocabulary, above)
	if v.Best != "" {
		v.Z = deviations(scores, self, indexOf(vocabulary, v.Best))
	}
	if s.Old.Kind == KindConcept && !above[s.Old.Key] && stays(s.Old.Key, v, s.Level, scores[self], vocabulary) {
		v.Title = Title{Kind: KindConcept, Key: s.Old.Key}
	}
	for _, kind := range []Kind{KindSpecies, KindOwn} {
		if t := term(s, whole, kind, above); t != "" {
			v.Title = Title{Kind: kind, Key: t}
		}
	}
	return v
}

// stays reports that the concept a region was named by still holds, and that the
// new one is not clearly better.
func stays(old string, v Verdict, level int, scores []float64, vocabulary []Learned) bool {
	i := indexOf(vocabulary, old)
	if i < 0 || scores == nil || !allowed(level, vocabulary[i]) {
		return false
	}
	return scores[i] >= keep*minScore && (v.Title.Kind == KindNone || v.Score-scores[i] < changeScore)
}

// term is the term of a kind that is on most of the region's pictures and rare
// outside it, the one that tells the most.
func term(s, whole Subject, kind Kind, above map[string]bool) string {
	outside := whole.Shown - s.Shown
	if s.Shown == 0 || outside <= 0 {
		return ""
	}
	best, lead := "", 0.0
	had := 0.0
	for t, n := range s.Terms {
		if t.Kind != kind || above[t.Text] {
			continue
		}
		in, out := float64(n)/float64(s.Shown), float64(whole.Terms[t]-n)/float64(outside)
		old := s.Old.Kind == kind && s.Old.Key == t.Text
		if old && in >= keep*mostInside && out <= rareOutside/keep {
			had = in - out
		} else if in < mostInside || out > rareOutside {
			continue
		}
		if d := in - out; d > lead || (d == lead && (best == "" || t.Text < best)) {
			best, lead = t.Text, d
		}
	}
	if had > 0 && lead-had < changeShare {
		return s.Old.Key
	}
	return best
}

func allowed(level int, c Learned) bool { return level > 0 || c.Broad() }

func indexOf(vocabulary []Learned, slug string) int {
	for i, c := range vocabulary {
		if c.Slug == slug {
			return i
		}
	}
	return -1
}

// concept is the concept a region is named by. Concepts of one family compete
// for the same pictures: when two of them are as good, the region has the name
// of the family.
func concept(level int, scores []float64, vocabulary []Learned, above map[string]bool) Verdict {
	best, rival, second := -1, -1, -1
	for i := range scores {
		if allowed(level, vocabulary[i]) && !above[vocabulary[i].Slug] && (best < 0 || scores[i] > scores[best]) {
			best = i
		}
	}
	if best < 0 {
		return Verdict{}
	}
	family := vocabulary[best].Family
	for i := range scores {
		if i == best || !allowed(level, vocabulary[i]) || above[vocabulary[i].Slug] {
			continue
		}
		if vocabulary[i].Family != family {
			if rival < 0 || scores[i] > scores[rival] {
				rival = i
			}
		} else if second < 0 || scores[i] > scores[second] {
			second = i
		}
	}
	v := Verdict{Best: vocabulary[best].Slug, Score: scores[best], Margin: math.Inf(1)}
	if rival >= 0 {
		v.Rival, v.Margin = vocabulary[rival].Slug, scores[best]-scores[rival]
	}
	if v.Score < minScore || v.Margin < minMargin {
		return v
	}
	if second >= 0 && scores[best]-scores[second] < minMargin {
		head := indexOf(vocabulary, family)
		if head < 0 || above[family] || scores[head] < minScore {
			return v
		}
		best = head
	}
	v.Title = Title{Kind: KindConcept, Key: vocabulary[best].Slug}
	return v
}

// deviations is how far a region's score of a concept is from the mean of its
// siblings', in their standard deviations.
func deviations(scores [][]float64, self, concept int) float64 {
	var n, sum, squares float64
	for _, s := range scores {
		if s != nil {
			n, sum, squares = n+1, sum+s[concept], squares+s[concept]*s[concept]
		}
	}
	spread := math.Sqrt(max(0, squares/n-sum/n*sum/n))
	if spread == 0 {
		return 0
	}
	return (scores[self][concept] - sum/n) / spread
}

// tellApart gives regions of one level with the same name a second term each,
// by what sets them apart from one another. One of them may do without; any
// other that has none loses its name.
func tellApart(subjects []Subject, out []Verdict, vocabulary []Learned) {
	type key struct {
		level int
		title Title
	}
	same := make(map[key][]int)
	var order []key
	for i, v := range out {
		if v.Title.Kind == KindNone {
			continue
		}
		k := key{subjects[i].Level, v.Title}
		if same[k] == nil {
			order = append(order, k)
		}
		same[k] = append(same[k], i)
	}
	for _, k := range order {
		group := same[k]
		if len(group) < 2 {
			continue
		}
		// The largest is the one that may do without.
		sort.SliceStable(group, func(a, b int) bool { return subjects[group[a]].Size > subjects[group[b]].Size })
		taken := map[string]bool{}
		for i, s := range group {
			scores := score(subjects, group, i, vocabulary)
			v := concept(1, scores, vocabulary, map[string]bool{k.title.Key: true})
			second, old := v.Title.Key, subjects[s].Old
			if old.Second != "" && old.Key == k.title.Key && stays(old.Second, v, 1, scores, vocabulary) {
				second = old.Second
			}
			switch {
			case second != "" && !taken[second]:
				out[s].Title.Second, taken[second] = second, true
			case !taken[""]:
				taken[""] = true
			default:
				out[s].Title = Title{}
			}
		}
	}
}

// Centres is the mean vector of each region's pictures, out of the reduced ones:
// the reduction keeps the directions in which regions differ.
func (b Basis) Centres(regions []Region, vectors [][]float32) [][]float32 {
	out := make([][]float32, len(regions))
	for i, r := range regions {
		centre := append([]float32(nil), b.Mean...)
		for k, x := range centreOf(vectors, r.Members) {
			for j, a := range b.Axes[k] {
				centre[j] += x * a
			}
		}
		out[i] = centre
	}
	return out
}

// Merge joins sibling regions that the vocabulary has one name for and that lie
// next to each other in meaning: they are one thing to the person. The top level
// keeps its fewest.
func Merge(regions []Region, basis Basis, vectors [][]float32, vocabulary []Learned) []Region {
	for {
		a, b := twins(regions, basis.Centres(regions, vectors), vocabulary)
		if a < 0 {
			return regions
		}
		regions = join(regions, a, b)
	}
}

// twins finds two siblings to join, -1 for none.
func twins(regions []Region, centres [][]float32, vocabulary []Learned) (a, b int) {
	siblings := make(map[int][]int)
	for i, r := range regions {
		siblings[r.Parent] = append(siblings[r.Parent], i)
	}
	subjects := make([]Subject, len(regions))
	for i, r := range regions {
		subjects[i] = Subject{Level: r.Level, Centre: centres[i], Size: len(r.Members)}
	}
	for parent := -1; parent < len(regions); parent++ {
		group := siblings[parent]
		if len(group) < 2 || (parent < 0 && len(group) <= minTop) {
			continue
		}
		names := make([]string, len(group))
		for i := range group {
			names[i] = concept(regions[group[i]].Level, score(subjects, group, i, vocabulary), vocabulary, nil).Title.Key
		}
		closest := func(i int) int {
			best, at := float32(math.Inf(1)), -1
			for j := range group {
				if d := distance2(centres[group[i]], centres[group[j]]); j != i && d < best {
					best, at = d, j
				}
			}
			return at
		}
		for i := range group {
			if j := closest(i); names[i] != "" && names[j] == names[i] {
				return min(group[i], group[j]), max(group[i], group[j])
			}
		}
	}
	return -1, -1
}

// join makes region b part of its sibling a. Two that were all of their parent
// leave it to their children.
func join(regions []Region, a, b int) []Region {
	parent, others := regions[a].Parent, 0
	for i, r := range regions {
		if r.Parent == parent && i != a && i != b {
			others++
		}
	}
	gone := map[int]bool{b: true}
	into := a
	if parent >= 0 && others == 0 {
		gone[a], into = true, parent
	} else {
		members := append(append([]int(nil), regions[a].Members...), regions[b].Members...)
		sort.Ints(members)
		regions[a].Members = members
	}
	index := make([]int, len(regions))
	var out []Region
	for i, r := range regions {
		if gone[i] {
			index[i] = into
			if into < i {
				index[i] = index[into]
			}
			continue
		}
		index[i] = len(out)
		if r.Parent >= 0 {
			r.Parent = index[r.Parent]
			r.Level = out[r.Parent].Level + 1
		}
		out = append(out, r)
	}
	return out
}

// Counted is on how many shown pictures of a deepest region a term is; the zero
// region is the pictures in none.
type Counted struct {
	Region id.ID
	Term   Term
	Assets int
}

// SubjectsOf is the regions of a map, and the whole map, as Name takes them: what
// is counted of a region counts for those around it.
func SubjectsOf(areas []Area, shown map[id.ID]int, counted []Counted) ([]Subject, Subject) {
	out, all := make([]Subject, len(areas)), Subject{Terms: map[Term]int{}}
	at := make(map[id.ID]int, len(areas))
	for i, a := range areas {
		at[a.ID] = i
		out[i] = Subject{ID: a.ID, Parent: a.Parent, Level: a.Level, Centre: a.Centroid, Size: a.Size, Old: a.Title, Terms: map[Term]int{}}
	}
	each := func(region id.ID, add func(*Subject)) {
		add(&all)
		for i, ok := at[region]; ok; i, ok = at[out[i].Parent] {
			add(&out[i])
		}
	}
	for region, n := range shown {
		each(region, func(s *Subject) { s.Shown += n })
	}
	for _, c := range counted {
		each(c.Region, func(s *Subject) { s.Terms[c.Term] += c.Assets })
	}
	return out, all
}
