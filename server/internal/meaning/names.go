package meaning

import (
	"math"
	"sort"
	"strings"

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

// The kinds: the person's own words (a tag, an album, a person they named, a
// place), a recognized species, the vocabulary.
const (
	KindNone    Kind = ""
	KindTag     Kind = "tag"
	KindAlbum   Kind = "album"
	KindPerson  Kind = "person"
	KindPlace   Kind = "place"
	KindSpecies Kind = "species"
	KindConcept Kind = "concept"
)

// own reports one of the person's own words.
func (k Kind) own() bool {
	return k == KindTag || k == KindAlbum || k == KindPerson || k == KindPlace
}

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
	// Old is the name it has, and Corrected whether the person gave it one or
	// hid it, so that this one is not read.
	Old       Title
	Corrected bool
}

// Learned is a concept with its vector.
type Learned struct {
	words.Concept
	Vector []float32
}

// reading is how a name reads, for comparing names: an album "Food" and the
// concept of food are the same to the person.
func (t Title) reading(vocabulary []Learned) string {
	if t.Kind == KindConcept {
		if i := indexOf(vocabulary, t.Key); i >= 0 {
			return strings.ToLower(vocabulary[i].En)
		}
	}
	return strings.ToLower(t.Key)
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

// Joined is a region that became part of another.
type Joined struct{ Gone, Into id.ID }

// Name names regions, parents before their children, as they are compared: a
// top-level region with the rest of the collection (all is its terms), a child
// with its siblings. No name is better than a wrong one: a region that nothing
// tells apart has none. Siblings of one name that lie next to each other in
// meaning are one thing to the person and become one region: it returns the
// regions that are left, a verdict for each, and what was joined, in order. A
// region the person corrected is theirs and joins nothing, and the top level
// keeps its fewest.
//
// Without a vocabulary only the terms are looked at, and a concept's name that is
// there stays.
func Name(subjects []Subject, all Subject, vocabulary []Learned) ([]Subject, []Verdict, []Joined) {
	var joined []Joined
	for {
		verdicts, siblings := name(subjects, all, vocabulary)
		into, gone := twins(subjects, verdicts, siblings, vocabulary)
		if into < 0 {
			tellApart(subjects, verdicts, vocabulary)
			return subjects, verdicts, joined
		}
		joined = append(joined, Joined{Gone: subjects[gone].ID, Into: subjects[into].ID})
		subjects = join(subjects, into, gone)
	}
}

// name judges each region by itself, and returns the siblings together.
func name(subjects []Subject, all Subject, vocabulary []Learned) ([]Verdict, [][]int) {
	out := make([]Verdict, len(subjects))
	at := make(map[id.ID]int, len(subjects))
	group := make(map[id.ID]int)
	var groups [][]int
	for i, s := range subjects {
		at[s.ID] = i
		g, ok := group[s.Parent]
		if !ok {
			g = len(groups)
			group[s.Parent], groups = g, append(groups, nil)
		}
		groups[g] = append(groups[g], i)
	}
	for _, siblings := range groups {
		parent, whole := subjects[siblings[0]].Parent, all
		above := map[string]bool{}
		for p := parent; !p.IsZero(); p = subjects[at[p]].Parent {
			if t := out[at[p]].Title; t.Kind != KindNone {
				above[t.reading(vocabulary)] = true
			}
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
	return out, groups
}

// twins finds two siblings that are to be one region, the larger first, -1 for
// none.
func twins(subjects []Subject, verdicts []Verdict, groups [][]int, vocabulary []Learned) (into, gone int) {
	for _, group := range groups {
		if len(group) < 3 || (subjects[group[0]].Level == 0 && len(group) <= minTop) {
			// Of two siblings what one is the other is not.
			continue
		}
		for _, i := range group {
			closest, best := float32(math.Inf(1)), -1
			for _, j := range group {
				if j == i || len(subjects[i].Centre) != len(subjects[j].Centre) {
					continue
				}
				if d := distance2(subjects[i].Centre, subjects[j].Centre); d < closest {
					closest, best = d, j
				}
			}
			if best < 0 || subjects[i].Corrected || subjects[best].Corrected || verdicts[i].Title.Kind == KindNone ||
				verdicts[i].Title.reading(vocabulary) != verdicts[best].Title.reading(vocabulary) {
				continue
			}
			if subjects[best].Size > subjects[i].Size {
				return best, i
			}
			return i, best
		}
	}
	return -1, -1
}

// join makes a region part of another, with what is inside it.
func join(subjects []Subject, into, gone int) []Subject {
	a, b := subjects[into], subjects[gone]
	terms := make(map[Term]int, len(a.Terms)+len(b.Terms))
	for _, from := range []map[Term]int{a.Terms, b.Terms} {
		for t, n := range from {
			terms[t] += n
		}
	}
	centre := make([]float32, len(a.Centre))
	share := float32(a.Size) / float32(a.Size+b.Size)
	for i := range centre {
		centre[i] = a.Centre[i]*share + b.Centre[i]*(1-share)
	}
	a.Terms, a.Centre, a.Size, a.Shown = terms, centre, a.Size+b.Size, a.Shown+b.Shown
	out := make([]Subject, 0, len(subjects)-1)
	for i, s := range subjects {
		switch {
		case i == gone:
			continue
		case i == into:
			s = a
		case s.Parent == b.ID:
			s.Parent = a.ID
		}
		out = append(out, s)
	}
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
	if vocabulary == nil && s.Old.Kind == KindConcept {
		v.Title = s.Old
	}
	if v.Best != "" {
		v.Z = deviations(scores, self, indexOf(vocabulary, v.Best))
	}
	if s.Old.Kind == KindConcept && !above[s.Old.reading(vocabulary)] && stays(s.Old.Key, v, s.Level, scores[self], vocabulary) {
		v.Title = Title{Kind: KindConcept, Key: s.Old.Key}
	}
	for _, kinds := range []func(Kind) bool{func(k Kind) bool { return k == KindSpecies }, Kind.own} {
		if t := term(s, whole, kinds, above); t.Kind != KindNone {
			v.Title = Title{Kind: t.Kind, Key: t.Text}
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
	return scores[i] >= keep*minScore && v.Score-scores[i] < changeScore
}

// term is the term of some kinds that is on most of the region's pictures and
// rare outside it, the one that tells the most; the zero Term for none.
func term(s, whole Subject, kinds func(Kind) bool, above map[string]bool) Term {
	outside := whole.Shown - s.Shown
	if s.Shown == 0 || outside <= 0 {
		return Term{}
	}
	var best, old Term
	var lead, had float64
	for t, n := range s.Terms {
		if !kinds(t.Kind) || above[strings.ToLower(t.Text)] {
			continue
		}
		in, out := float64(n)/float64(s.Shown), float64(whole.Terms[t]-n)/float64(outside)
		if s.Old.Kind == t.Kind && s.Old.Key == t.Text && in >= keep*mostInside && out <= rareOutside/keep {
			old, had = t, in-out
		} else if in < mostInside || out > rareOutside {
			continue
		}
		d := in - out
		if d > lead || (d == lead && (t.Text < best.Text || (t.Text == best.Text && t.Kind < best.Kind))) {
			best, lead = t, d
		}
	}
	if had > 0 && lead-had < changeShare {
		return old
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
		if allowed(level, vocabulary[i]) && !above[strings.ToLower(vocabulary[i].En)] && (best < 0 || scores[i] > scores[best]) {
			best = i
		}
	}
	if best < 0 {
		return Verdict{}
	}
	family := vocabulary[best].Family
	for i := range scores {
		if i == best || !allowed(level, vocabulary[i]) || above[strings.ToLower(vocabulary[i].En)] {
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
	v := Verdict{Best: vocabulary[best].Slug, Score: scores[best], Margin: scores[best]}
	if rival >= 0 {
		v.Rival, v.Margin = vocabulary[rival].Slug, scores[best]-scores[rival]
	}
	if v.Score < minScore || v.Margin < minMargin {
		return v
	}
	if second >= 0 && scores[best]-scores[second] < minMargin {
		head := indexOf(vocabulary, family)
		if head < 0 || above[strings.ToLower(vocabulary[head].En)] || scores[head] < minScore {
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

// tellApart gives regions of one level that read the same a second term each, by
// what sets them apart from one another. One of them may do without; any other
// that has none loses its name. What the person named or hid is not read.
func tellApart(subjects []Subject, out []Verdict, vocabulary []Learned) {
	type key struct {
		level   int
		reading string
	}
	same := make(map[key][]int)
	var order []key
	for i, v := range out {
		// A name that was kept for want of a vocabulary is told apart already.
		if v.Title.Kind == KindNone || v.Title.Second != "" || subjects[i].Corrected {
			continue
		}
		k := key{subjects[i].Level, v.Title.reading(vocabulary)}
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
			v := concept(1, scores, vocabulary, map[string]bool{k.reading: true})
			second, old := v.Title.Key, subjects[s].Old
			if old.Second != "" && old.Key == out[s].Title.Key && stays(old.Second, v, 1, scores, vocabulary) {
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
		out[i] = Subject{ID: a.ID, Parent: a.Parent, Level: a.Level, Centre: a.Centroid, Size: a.Size, Old: a.Title,
			Corrected: a.Custom != "" || a.Hidden, Terms: map[Term]int{}}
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
