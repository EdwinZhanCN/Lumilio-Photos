package meaning

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strings"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/meaning/words"
)

// A name is a term that is on most of a region's pictures and rare on those of
// the regions beside it. That holds for the person's own words, for a species and
// for a concept of the vocabulary alike: none of it is a distance in meaning,
// which would be right for one model and one collection. A picture is of the few
// families of concepts it is nearest to in the whole vocabulary, as seen from the
// middle between the regions compared, and in each of the concept it is nearest
// to (see weigh).
const (
	mostInside  = 0.5
	rareOutside = 0.15
	// perPicture is how many families a picture is of.
	perPicture = 2
	// Sampled is how many of a region's pictures are asked which concepts they
	// are of: a share of so many is right to some 6 points.
	Sampled = 64
	// A name that was there stays while it holds keep of what it needed, unless
	// the new one leads it by changeShare.
	keep        = 0.8
	changeShare = 0.15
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
	// Near is how near each of a sample of its pictures is to each concept of the
	// vocabulary (Likeness), nil while that is not known.
	Near [][]float32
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

// Likeness is how near each picture is to each concept, by their vectors.
func Likeness(vectors [][]float32, vocabulary []Learned) [][]float32 {
	out := make([][]float32, len(vectors))
	for i, v := range vectors {
		row := make([]float32, len(vocabulary))
		for k, c := range vocabulary {
			if len(c.Vector) == len(v) {
				row[k] = dot(v, c.Vector)
			}
		}
		out[i] = row
	}
	return out
}

// Verdict is why a region has its name, for the log.
type Verdict struct {
	Title Title
	// Best is the concept that leads, whether or not it won, with the share of
	// the region's pictures that are of it and of those beside the region.
	Best            string
	Inside, Outside float64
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
	known := map[string]weighed{}
	for {
		verdicts, siblings := name(subjects, all, vocabulary, known)
		into, gone := twins(subjects, verdicts, siblings, vocabulary)
		if into < 0 {
			tellApart(subjects, verdicts, vocabulary)
			return subjects, verdicts, joined
		}
		joined = append(joined, Joined{Gone: subjects[gone].ID, Into: subjects[into].ID})
		subjects = join(subjects, into, gone)
	}
}

// name judges each region by itself, and returns the siblings together. known is
// what siblings were weighed to be before: a join changes those of one or two
// regions only.
func name(subjects []Subject, all Subject, vocabulary []Learned, known map[string]weighed) ([]Verdict, [][]int) {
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
		key := strings.Join(slices.Sorted(maps.Keys(above)), "\n")
		for _, s := range siblings {
			// A region that another joined has another size.
			key += fmt.Sprint("\n", subjects[s].ID, subjects[s].Size)
		}
		w, ok := known[key]
		if !ok {
			w = weigh(subjects, siblings, vocabulary, above)
			known[key] = w
		}
		for i, s := range siblings {
			out[s] = judge(subjects[s], whole, w, i, vocabulary, above)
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
	a.Near = append(some(a.Near, int(math.Round(float64(share)*Sampled))), some(b.Near, int(math.Round(float64(1-share)*Sampled)))...)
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

// some is an even sample of at most n rows.
func some(rows [][]float32, n int) [][]float32 {
	if len(rows) <= n {
		return rows[:len(rows):len(rows)]
	}
	out := make([][]float32, n)
	for i := range out {
		out[i] = rows[i*len(rows)/n]
	}
	return out
}

// weighed is what the pictures of some regions are of, by region and concept.
type weighed struct {
	// sizes are 0 for a region none of whose pictures is known.
	sizes []float64
	// share is the share of the region's sample that is of the concept, and of a
	// broad concept the share that is of any of its family.
	share [][]float64
	// lean is how much nearer the region's sample is to the concept than the
	// middle between the regions, in the mean.
	lean [][]float64
}

// weigh asks the sampled pictures of some regions which concepts they are of:
// the nearest few of the whole vocabulary but what skip names, each of another
// family, as seen from the middle between the regions. From there a concept that
// all of them are near to is near to none, however many pictures one of them has.
func weigh(subjects []Subject, regions []int, vocabulary []Learned, skip map[string]bool) weighed {
	w := weighed{sizes: make([]float64, len(regions)), share: make([][]float64, len(regions)), lean: make([][]float64, len(regions))}
	middle := make([]float64, len(vocabulary))
	known := 0.0
	for i, r := range regions {
		w.share[i], w.lean[i] = make([]float64, len(vocabulary)), make([]float64, len(vocabulary))
		near := subjects[r].Near
		if len(near) == 0 {
			continue
		}
		known++
		w.sizes[i] = float64(subjects[r].Size)
		for _, picture := range near {
			for k := range vocabulary {
				w.lean[i][k] += float64(picture[k]) / float64(len(near))
			}
		}
		for k := range vocabulary {
			middle[k] += w.lean[i][k]
		}
	}
	family, out := make([]int, len(vocabulary)), make([]bool, len(vocabulary))
	at := make(map[string]int, len(vocabulary))
	for k, c := range vocabulary {
		at[c.Slug] = k
		middle[k] /= max(known, 1)
	}
	for k, c := range vocabulary {
		family[k], out[k] = k, skip[strings.ToLower(c.En)]
		if head, ok := at[c.Family]; ok {
			family[k] = head
		}
	}
	for i, r := range regions {
		near := subjects[r].Near
		for k := range vocabulary {
			if len(near) > 0 {
				w.lean[i][k] -= middle[k]
			}
		}
		for _, picture := range near {
			for _, k := range nearestOf(picture, middle, family, out) {
				w.share[i][family[k]]++
				if k != family[k] {
					w.share[i][k]++
				}
			}
		}
		for k := range vocabulary {
			w.share[i][k] /= float64(max(len(near), 1))
		}
	}
	return w
}

// nearestOf is the concepts a picture is nearest to, one of each family, of those
// it is nearer to than the middle is.
func nearestOf(picture []float32, middle []float64, family []int, out []bool) []int {
	of := make([]int, 0, perPicture+1)
	lead := func(k int) float64 { return float64(picture[k]) - middle[k] }
	for k := range middle {
		if out[k] || lead(k) <= 0 {
			continue
		}
		if at := slices.IndexFunc(of, func(o int) bool { return family[o] == family[k] }); at >= 0 {
			if lead(of[at]) >= lead(k) {
				continue
			}
			of = slices.Delete(of, at, at+1)
		}
		at := len(of)
		for at > 0 && lead(of[at-1]) < lead(k) {
			at--
		}
		of = slices.Insert(of, at, k)
		of = of[:min(len(of), perPicture)]
	}
	return of
}

// outside is the share of the pictures beside region i that are of concept k; 1
// when there is no other region. One that is mostly of it too is a twin, not
// what the region has to differ from: the nearer to that a region is, the less it
// counts.
func (w weighed) outside(i, k int) float64 {
	var of, all float64
	for j, size := range w.sizes {
		if j == i {
			continue
		}
		size *= min(1, max(0, (mostInside-w.share[j][k])/(mostInside-rareOutside)))
		of, all = of+size*w.share[j][k], all+size
	}
	if all == 0 {
		return 1
	}
	return of / all
}

func (w weighed) lead(i, k int) float64 { return w.share[i][k] - w.outside(i, k) }

// before reports that concept a tells more of a region than b: it leads by more, or
// by as much and the pictures lean to it more.
func (w weighed) before(i, a, b int) bool {
	if d := w.lead(i, a) - w.lead(i, b); math.Abs(d) > 1e-9 {
		return d > 0
	}
	return w.lean[i][a] > w.lean[i][b]
}

// names reports that a concept is on most of a region's pictures and rare beside
// it, or with slack a little less.
func (w weighed) names(i, k int, slack float64) bool {
	return w.share[i][k] >= mostInside*slack && w.outside(i, k) <= rareOutside/slack
}

func judge(s, whole Subject, w weighed, self int, vocabulary []Learned, above map[string]bool) Verdict {
	v := concept(s.Level, w, self, vocabulary, above)
	if vocabulary == nil && s.Old.Kind == KindConcept {
		v.Title = s.Old
	}
	if s.Old.Kind == KindConcept && !above[s.Old.reading(vocabulary)] && stays(s.Old.Key, v.Title.Key, s.Level, w, self, vocabulary) {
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
// new one, "" for none, is not clearly better. Inside a region a name that says
// more takes the place of its family's as soon as it can, and gives it back only
// when it no longer holds.
func stays(old, fresh string, level int, w weighed, self int, vocabulary []Learned) bool {
	i := indexOf(vocabulary, old)
	if i < 0 || !allowed(level, vocabulary[i]) || !w.names(self, i, keep) {
		return false
	}
	j := indexOf(vocabulary, fresh)
	if j >= 0 && i != j && level > 0 {
		if vocabulary[j].Family == old {
			return false
		}
		if vocabulary[i].Family == fresh {
			return true
		}
	}
	return j < 0 || w.lead(self, j)-w.lead(self, i) < changeShare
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

// concept is the concept a region is named by: of those that name it the one that
// leads, and inside a region one that says more than its family does before the
// family.
func concept(level int, w weighed, self int, vocabulary []Learned, above map[string]bool) Verdict {
	best, won, says := -1, -1, false
	for k, c := range vocabulary {
		if !allowed(level, c) || above[strings.ToLower(c.En)] {
			continue
		}
		if best < 0 || w.before(self, k, best) {
			best = k
		}
		if more := level > 0 && !c.Broad(); w.names(self, k, 1) && (won < 0 || (more && !says) || (more == says && w.before(self, k, won))) {
			won, says = k, more
		}
	}
	if best < 0 {
		return Verdict{}
	}
	v := Verdict{Best: vocabulary[best].Slug, Inside: w.share[self][best], Outside: w.outside(self, best)}
	if won >= 0 {
		v.Title = Title{Kind: KindConcept, Key: vocabulary[won].Slug}
	}
	return v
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
		taken, skip := map[string]bool{}, map[string]bool{k.reading: true}
		w := weigh(subjects, group, vocabulary, skip)
		for i, s := range group {
			second, old := concept(1, w, i, vocabulary, skip).Title.Key, subjects[s].Old
			if old.Second != "" && old.Key == out[s].Title.Key && stays(old.Second, second, 1, w, i, vocabulary) {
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
