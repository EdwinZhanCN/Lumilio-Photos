package meaning

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/meaning/words"
)

// made is a collection whose subjects are known, in a space made like the one of
// a real model: pictures and words lie apart, each all to one side, and a picture
// leans only a little to the words for it.
type made struct {
	vectors [][]float32
	// of is the family each picture is of, "" for something the vocabulary has no
	// word for, and kind the child of it.
	of, kind   []string
	vocabulary []Learned
}

const (
	madeDims     = 768
	madeFamilies = 100
	madeChildren = 3
)

// photographed makes n pictures of some subjects, each of a family of its own and
// the first of them on a share of all the pictures. lean is how much the model's
// pictures lean to the words for them, and strange how many of the subjects, the
// last ones, have no word. With alike the first two are of one family.
func photographed(seed uint64, n, subjects, strange int, share, lean float64, alike bool) made {
	random := splitmix(seed)
	direction := func() []float64 {
		v := make([]float64, madeDims)
		var sum float64
		for i := range v {
			v[i] = random.normal()
			sum += v[i] * v[i]
		}
		for i := range v {
			v[i] /= math.Sqrt(sum)
		}
		return v
	}
	unit := func(parts ...[]float64) []float32 {
		out, sum := make([]float32, madeDims), 0.0
		for i := range out {
			x := 0.0
			for _, p := range parts {
				x += p[i]
			}
			out[i] = float32(x)
			sum += x * x
		}
		for i := range out {
			out[i] = float32(float64(out[i]) / math.Sqrt(sum))
		}
		return out
	}
	times := func(s float64, v []float64) []float64 {
		out := slices.Clone(v)
		for i := range out {
			out[i] *= s
		}
		return out
	}
	m := made{}
	language, camera := direction(), direction()
	word := make([][][]float64, madeFamilies)
	for f := range word {
		family, slug := direction(), fmt.Sprintf("family-%d", f)
		m.vocabulary = append(m.vocabulary, Learned{words.Concept{Slug: slug, Family: slug, En: slug}, unit(times(0.78, language), times(0.58, family), times(0.22, direction()))})
		for c := range madeChildren {
			own, child := direction(), fmt.Sprintf("%s-%d", slug, c)
			word[f] = append(word[f], []float64(nil))
			for i := range family {
				word[f][c] = append(word[f][c], 0.74*family[i]+0.67*own[i])
			}
			m.vocabulary = append(m.vocabulary, Learned{words.Concept{Slug: child, Family: slug, En: child}, unit(times(0.78, language), times(0.63, word[f][c]))})
		}
	}
	looks := make([][madeChildren + 1][]float64, subjects)
	for s := range looks {
		for c := range looks[s] {
			looks[s][c] = direction()
		}
	}
	for range n {
		s := 0
		if random.unit() >= share {
			s = 1 + random.intn(subjects-1)
		}
		c := random.intn(madeChildren)
		parts := [][]float64{times(0.7, camera), times(0.45, looks[s][madeChildren]), times(0.35, looks[s][c]), times(0.45, direction()), times(lean/2, word[random.intn(madeFamilies)][random.intn(madeChildren)])}
		family, child := "", ""
		if s < subjects-strange {
			if alike && s == 1 {
				s = 0
			}
			family = fmt.Sprintf("family-%d", s)
			child = fmt.Sprintf("%s-%d", family, c)
			parts = append(parts, times(lean, word[s][c]))
		}
		m.vectors, m.of, m.kind = append(m.vectors, unit(parts...)), append(m.of, family), append(m.kind, child)
	}
	return m
}

// tally is how the regions of one subject were named: by it, by another, not at
// all; and how many are of a subject that has no word, and how many of those got a
// name.
type tally struct{ right, wrong, empty, strange, invented int }

// name divides and names the collection, and tells how it went with the regions of
// the top level and with those inside them.
func (m made) name(t *testing.T) (top, inside tally) {
	t.Helper()
	basis := FitBasis(m.vectors)
	reduced := make([][]float32, len(m.vectors))
	for i, v := range m.vectors {
		reduced[i] = basis.Reduce(v)
	}
	regions, err := Divide(reduced, func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	centres := basis.Centres(regions, reduced)
	subjects := make([]Subject, len(regions))
	members := map[id.ID][]int{}
	for i, r := range regions {
		subjects[i] = Subject{ID: id.Nth(uint64(i + 1)), Level: r.Level, Centre: centres[i], Size: len(r.Members), Shown: len(r.Members)}
		if r.Parent >= 0 {
			subjects[i].Parent = id.Nth(uint64(r.Parent + 1))
		}
		var some [][]float32
		for j := range min(Sampled, len(r.Members)) {
			some = append(some, m.vectors[r.Members[j*len(r.Members)/min(Sampled, len(r.Members))]])
		}
		subjects[i].Near, members[subjects[i].ID] = Likeness(some, m.vocabulary), r.Members
	}
	left, verdicts, joined := Name(subjects, Subject{Shown: len(m.vectors)}, m.vocabulary)
	for _, j := range joined {
		members[j.Into] = append(slices.Clone(members[j.Into]), members[j.Gone]...)
	}
	// mostly is what nine in ten of the pictures are, if anything.
	mostly := func(pictures []int, of []string) (string, bool) {
		count := map[string]int{}
		for _, p := range pictures {
			count[of[p]]++
		}
		for what, n := range count {
			if 10*n >= 9*len(pictures) {
				return what, true
			}
		}
		return "", false
	}
	for i, s := range left {
		family, ok := mostly(members[s.ID], m.of)
		if !ok {
			continue
		}
		to, name := &top, verdicts[i].Title.Key
		right := name == family
		if s.Level > 0 {
			to = &inside
			child, one := mostly(members[s.ID], m.kind)
			right = right || (strings.HasPrefix(name, family+"-") && (!one || name == child))
		}
		switch {
		case family == "":
			if to.strange++; name != "" {
				to.invented++
			}
		case name == "":
			to.empty++
		case right:
			to.right++
		default:
			to.wrong++
		}
	}
	return top, inside
}

// The rule for a name holds for a collection of any size and make-up, and for a
// model whose pictures lean to words more or less: none of it is fitted to one.
func TestNamesOfAnyCollection(t *testing.T) {
	for _, c := range []struct {
		name                 string
		n, subjects, strange int
		share, lean          float64
		alike                bool
		// The least share of the regions of one subject that have its name.
		least float64
	}{
		{"an ordinary one", 600, 8, 2, 0.125, 0.2, false, 0.8},
		{"another model, that tells less", 600, 8, 2, 0.125, 0.14, false, 0.5},
		{"another model, that tells more", 600, 8, 2, 0.125, 0.4, false, 0.9},
		{"as small as a map can be", MinRegions, 6, 2, 0.17, 0.2, false, 0.6},
		{"three subjects", 200, 3, 1, 0.34, 0.2, false, 0},
		{"mostly one subject", 800, 7, 2, 0.6, 0.2, false, 0.6},
		{"many subjects", 1000, 14, 4, 0.07, 0.2, false, 0.6},
		{"two subjects of one family", 600, 8, 2, 0.125, 0.2, true, 0.8},
		{"nothing the vocabulary knows", 400, 6, 6, 0.17, 0.2, false, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var top, inside tally
			for seed := range uint64(4) {
				a, b := photographed(seed+1, c.n, c.subjects, c.strange, c.share, c.lean, c.alike).name(t)
				for _, x := range []struct{ to, from *tally }{{&top, &a}, {&inside, &b}} {
					x.to.right, x.to.wrong, x.to.empty = x.to.right+x.from.right, x.to.wrong+x.from.wrong, x.to.empty+x.from.empty
					x.to.strange, x.to.invented = x.to.strange+x.from.strange, x.to.invented+x.from.invented
				}
			}
			if top.wrong+inside.wrong > 0 || float64(top.right) < c.least*float64(top.right+top.empty) {
				t.Errorf("named %+v, inside %+v", top, inside)
			}
			// What has no word leans to some word by chance, now and then enough.
			if 10*top.invented > top.strange || 10*inside.invented > inside.strange {
				t.Errorf("names for what has no word: %+v, inside %+v", top, inside)
			}
		})
	}
}
