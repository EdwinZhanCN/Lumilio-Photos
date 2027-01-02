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
	// word for.
	of         []string
	vocabulary []Learned
}

const (
	madeDims     = 768
	madeFamilies = 100
	madeChildren = 3
)

// photographed makes n pictures of some subjects, each of a family of its own and
// the first of them on a share of all the pictures. lean is how much the model's
// pictures lean to the words for them, and strange how many of the subjects have
// no word.
func photographed(seed uint64, n, subjects, strange int, share, lean float64) made {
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
	looks := make([][]float64, subjects)
	for s := range looks {
		looks[s] = direction()
	}
	for range n {
		s := 0
		if random.unit() >= share {
			s = 1 + random.intn(subjects-1)
		}
		parts := [][]float64{times(0.7, camera), times(0.45, looks[s]), times(0.45, direction()), times(lean/2, word[random.intn(madeFamilies)][random.intn(madeChildren)])}
		family := ""
		if s < subjects-strange {
			family = fmt.Sprintf("family-%d", s)
			parts = append(parts, times(lean, word[s][random.intn(madeChildren)]))
		}
		m.vectors, m.of = append(m.vectors, unit(parts...)), append(m.of, family)
	}
	return m
}

// named divides and names the collection, and tells of the top-level regions that
// are of one subject how many have its name, another's and none; and of those of a
// subject that has no word, how many there are and how many have a name.
func (m made) named(t *testing.T) (right, wrong, empty, strange, invented int) {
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
	for i, r := range regions {
		subjects[i] = Subject{ID: id.Nth(uint64(i + 1)), Level: r.Level, Centre: centres[i], Size: len(r.Members), Shown: len(r.Members)}
		if r.Parent >= 0 {
			subjects[i].Parent = id.Nth(uint64(r.Parent + 1))
		}
		var some [][]float32
		for j := range min(Sampled, len(r.Members)) {
			some = append(some, m.vectors[r.Members[j*len(r.Members)/min(Sampled, len(r.Members))]])
		}
		subjects[i].Near = Likeness(some, m.vocabulary)
	}
	_, verdicts, joined := Name(slices.Clone(subjects), Subject{Shown: len(m.vectors)}, m.vocabulary)
	if joined != nil {
		return
	}
	for i, r := range regions {
		if r.Level > 0 {
			continue
		}
		count := map[string]int{}
		for _, p := range r.Members {
			count[m.of[p]]++
		}
		for family, c := range count {
			if 10*c < 9*len(r.Members) {
				continue
			}
			switch key := verdicts[i].Title.Key; {
			case family == "":
				if strange++; key != "" {
					invented++
				}
			case key == "":
				empty++
			case strings.HasPrefix(key+"-", family+"-"):
				right++
			default:
				wrong++
			}
		}
	}
	return right, wrong, empty, strange, invented
}

// The rule for a name holds for a collection of any size and make-up, and for a
// model whose pictures lean to words more or less: none of it is fitted to one.
func TestNamesOfAnyCollection(t *testing.T) {
	for _, c := range []struct {
		name                 string
		n, subjects, strange int
		share, lean          float64
		// The least share of the regions of one subject that have its name.
		least float64
	}{
		{"an ordinary one", 600, 8, 2, 0.125, 0.2, 0.8},
		{"another model, that tells less", 600, 8, 2, 0.125, 0.14, 0.5},
		{"another model, that tells more", 600, 8, 2, 0.125, 0.4, 0.9},
		{"as small as a map can be", MinRegions, 6, 2, 0.17, 0.2, 0.6},
		{"three subjects", 200, 3, 1, 0.34, 0.2, 0},
		{"mostly one subject", 800, 7, 2, 0.6, 0.2, 0.6},
		{"many subjects", 1000, 14, 4, 0.07, 0.2, 0.6},
		{"nothing the vocabulary knows", 400, 6, 6, 0.17, 0.2, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var right, wrong, empty, strange, invented int
			for seed := range uint64(4) {
				r, w, e, s, i := photographed(seed+1, c.n, c.subjects, c.strange, c.share, c.lean).named(t)
				right, wrong, empty, strange, invented = right+r, wrong+w, empty+e, strange+s, invented+i
			}
			// What has no word leans to some word by chance, now and then enough.
			if wrong > 0 || 10*invented > strange || float64(right) < c.least*float64(right+empty) {
				t.Errorf("%d named right, %d wrong, %d not; of %d that have no word %d named", right, wrong, empty, strange, invented)
			}
		})
	}
}
