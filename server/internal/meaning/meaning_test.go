package meaning

import (
	"errors"
	"math"
	"runtime"
	"slices"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/id"
)

// collection is n unit vectors of dims around subjects centres, each subject
// with two nearby topics; kind is each vector's subject.
func collection(n, dims, subjects int, seed uint64) (vectors [][]float32, kind []int) {
	rng := splitmix(seed)
	centre := func(around []float32, far float64) []float32 {
		v := make([]float32, dims)
		for i := range v {
			v[i] = float32(rng.normal() * far)
			if around != nil {
				v[i] += around[i]
			}
		}
		return v
	}
	var topics [][]float32
	for range subjects {
		subject := centre(nil, 1)
		topics = append(topics, centre(subject, 0.45), centre(subject, 0.45))
	}
	for i := range n {
		topic := i % len(topics)
		v := centre(topics[topic], 0.35)
		length := math.Sqrt(float64(dot(v, v)))
		for j := range v {
			v[j] = float32(float64(v[j]) / length)
		}
		vectors, kind = append(vectors, v), append(kind, topic/2)
	}
	return vectors, kind
}

func reduced(vectors [][]float32) [][]float32 {
	b := FitBasis(vectors[:min(len(vectors), MaxSample)])
	out := make([][]float32, len(vectors))
	for i, v := range vectors {
		out[i] = b.Reduce(v)
	}
	return out
}

func counter() func() id.ID { return new(id.Sequence).New }

func TestBasisKeepsDistances(t *testing.T) {
	vectors, _ := collection(600, 96, 6, 1)
	small := reduced(vectors)
	if len(small[0]) != Dims {
		t.Fatalf("%d dimensions", len(small[0]))
	}
	b := FitBasis(vectors)
	for i, a := range b.Axes {
		for j, c := range b.Axes[:i+1] {
			want := 0.0
			if i == j {
				want = 1
			}
			if math.Abs(float64(dot(a, c))-want) > 1e-3 {
				t.Fatalf("axes %d and %d: %v", i, j, dot(a, c))
			}
		}
	}
	// The topics are what the collection varies by: the reduction keeps them.
	same, other := distance2(small[0], small[12]), distance2(small[0], small[4])
	if same*2 > other {
		t.Errorf("one topic %v apart, two subjects %v", same, other)
	}
}

// A collection of one picture many times, or of fewer pictures than dimensions,
// has a basis without an axis for what does not vary.
func TestBasisOfFewDirections(t *testing.T) {
	v := []float32{0.6, 0.8, 0}
	if b := FitBasis([][]float32{v, v, v}); len(b.Axes) != 0 || len(b.Reduce(v)) != 0 {
		t.Errorf("identical vectors vary along %v", b.Axes)
	}
	if b := FitBasis([][]float32{{1, 0, 0}, {0, 1, 0}}); len(b.Axes) != 1 {
		t.Errorf("two vectors: %d axes", len(b.Axes))
	}
	if b := FitBasis(nil); b.Mean != nil {
		t.Errorf("no vectors: %v", b)
	}
}

func TestUsable(t *testing.T) {
	nan, inf := float32(math.NaN()), float32(math.Inf(1))
	for _, v := range [][]float32{nil, {0, 0}, {1, nan}, {inf, 1}} {
		if Usable(v) {
			t.Errorf("%v is usable", v)
		}
	}
	if !Usable([]float32{0, 0.5}) {
		t.Error("an ordinary vector is not usable")
	}
}

func TestDivide(t *testing.T) {
	vectors, kind := collection(900, 64, 6, 7)
	regions := divide(reduced(vectors))
	var top []Region
	for i, r := range regions {
		if r.Level == 0 {
			top = append(top, r)
			if r.Parent != -1 {
				t.Errorf("top region %d has parent %d", i, r.Parent)
			}
			continue
		}
		parent := regions[r.Parent]
		if r.Parent >= i || parent.Level != r.Level-1 || len(r.Members) < minChild {
			t.Errorf("region %d: %+v under %d", i, r.Level, r.Parent)
		}
		for _, m := range r.Members {
			if _, in := slices.BinarySearch(parent.Members, m); !in {
				t.Fatalf("region %d holds %d, which its parent does not", i, m)
			}
		}
	}
	if len(top) < minTop || len(top) > maxTop {
		t.Fatalf("%d top regions", len(top))
	}
	seen := 0
	for _, r := range top {
		seen += len(r.Members)
		votes := map[int]int{}
		for _, m := range r.Members {
			votes[kind[m]]++
		}
		most := 0
		for _, v := range votes {
			most = max(most, v)
		}
		if float64(most) < 0.95*float64(len(r.Members)) {
			t.Errorf("a region mixes subjects: %v", votes)
		}
	}
	if seen != len(vectors) {
		t.Errorf("top regions hold %d of %d", seen, len(vectors))
	}
	for i, d := range Deepest(regions, len(vectors)) {
		if d < 0 || !slices.Contains(regions[d].Members, i) {
			t.Fatalf("picture %d in region %d", i, d)
		}
	}
	if got := divide(reduced(vectors[:MinRegions-1])); got != nil {
		t.Errorf("%d regions of a small collection", len(got))
	}
	same := make([][]float32, MinRegions)
	for i := range same {
		same[i] = []float32{1, 2}
	}
	if got := divide(same); len(got) != 1 {
		t.Errorf("%d regions of one picture many times", len(got))
	}
}

// closeness is the share of each picture's five nearest on the map that are of
// its subject.
func closeness(points []Point, kind []int) float64 {
	hits, total := 0, 0
	for i := 0; i < len(points); i += 7 {
		type far struct {
			d float64
			k int
		}
		var all []far
		for j, p := range points {
			if j != i {
				all = append(all, far{math.Hypot(p.X-points[i].X, p.Y-points[i].Y), kind[j]})
			}
		}
		slices.SortFunc(all, func(a, b far) int { return int(math.Copysign(1, a.d-b.d)) })
		for _, f := range all[:5] {
			total++
			if f.k == kind[i] {
				hits++
			}
		}
	}
	return float64(hits) / float64(total)
}

func goOn() error { return nil }

func divide(vectors [][]float32) []Region {
	regions, _ := Divide(vectors, goOn)
	return regions
}

func lay(vectors [][]float32, old []*Point) []Point {
	small := reduced(vectors)
	if old == nil {
		old = make([]*Point, len(vectors))
	}
	points, _ := Layout(small, Order(Deepest(divide(small), len(vectors))), old, goOn)
	return points
}

func TestLayout(t *testing.T) {
	vectors, kind := collection(5200, 64, 7, 3)
	points := lay(vectors, nil)
	if c := closeness(points, kind); c < 0.95 {
		t.Errorf("%.2f of the nearest are of one subject", c)
	}
	apart := 0
	for i, p := range points {
		if p.X < 0 || p.X > 1 || p.Y < 0 || p.Y > 1 {
			t.Fatalf("picture %d at %v", i, p)
		}
		if i > 0 && math.Hypot(p.X-points[i-1].X, p.Y-points[i-1].Y) > 1e-4 {
			apart++
		}
	}
	if apart < len(points)*9/10 {
		t.Errorf("only %d pictures have a place of their own", apart)
	}
	before := runtime.GOMAXPROCS(1)
	defer runtime.GOMAXPROCS(before)
	if again := lay(vectors, nil); !slices.Equal(points, again) {
		t.Error("the map depends on the number of cores")
	}
}

// The pictures of the map before stay where they were when more of the same
// join, and nearly so when a subject it did not know needs room.
func TestLayoutHoldsStill(t *testing.T) {
	for name, c := range map[string]struct {
		known func(i, subject int) bool
		moved float64
	}{
		"more of the same": {func(i, _ int) bool { return i < 1000 }, 0.03},
		"a new subject":    {func(_, subject int) bool { return subject < 5 }, 0.15},
	} {
		all, subjects := collection(1100, 64, 6, 5)
		var vectors [][]float32
		var kind []int
		for _, known := range []bool{true, false} {
			for i, k := range subjects {
				if c.known(i, k) == known {
					vectors, kind = append(vectors, all[i]), append(kind, k)
				}
			}
		}
		n := 0
		for i, k := range subjects {
			if c.known(i, k) {
				n++
			}
		}
		first := lay(vectors[:n], nil)
		old := make([]*Point, len(vectors))
		for i := range first {
			old[i] = &first[i]
		}
		second := lay(vectors, old)
		var moved float64
		for i, p := range first {
			moved += math.Hypot(p.X-second[i].X, p.Y-second[i].Y)
		}
		if moved /= float64(n); moved > c.moved {
			t.Errorf("%s: pictures moved %.3f of the map on average", name, moved)
		}
		if c := closeness(second, kind); c < 0.95 {
			t.Errorf("%s: %.2f of the nearest are of one subject", name, c)
		}
	}
}

func TestLayoutOfAFew(t *testing.T) {
	for n := range 8 {
		vectors, _ := collection(max(n, 1), 16, 3, 9)
		points := lay(vectors[:n], nil)
		if len(points) != n {
			t.Fatalf("%d places for %d pictures", len(points), n)
		}
		for _, p := range points {
			if math.IsNaN(p.X+p.Y) || p != (Point{clampUnit(p.X), clampUnit(p.Y)}) {
				t.Fatalf("%d pictures: %v", n, points)
			}
		}
	}
	// One picture kept many times has no direction to lay out along, and its
	// copies still get places of their own, without a pair of them being looked
	// at twice over.
	same := make([][]float32, 20_000)
	for i := range same {
		same[i] = []float32{1, 0, 0}
	}
	points := lay(same, nil)
	places := map[Point]bool{}
	for _, p := range points {
		places[p] = true
	}
	if len(places) != len(same) {
		t.Errorf("%d equal pictures share %d places", len(same), len(places))
	}
}

// Turning, mirroring, scaling and moving a map is undone by align.
func TestAlign(t *testing.T) {
	rng := splitmix(4)
	for _, mirrored := range []float64{1, -1} {
		const known = 50
		old := make([]*Point, known+1)
		points := make([]Point, known+1)
		for i := range known {
			old[i] = &Point{rng.unit(), rng.unit()}
			x, y := old[i].X*3, old[i].Y*3*mirrored
			points[i] = Point{x*math.Cos(2) - y*math.Sin(2) + 5, x*math.Sin(2) + y*math.Cos(2) - 4}
		}
		// A picture the map did not hold moves with the rest.
		points[known] = points[0]
		align(points, old)
		old[known] = old[0]
		for i, o := range old {
			if math.Hypot(points[i].X-o.X, points[i].Y-o.Y) > 1e-9 {
				t.Fatalf("mirrored %v: point %d at %v, was %v", mirrored, i, points[i], *o)
			}
		}
	}
}

func TestMatch(t *testing.T) {
	newID := counter()
	a, b, c := newID(), newID(), newID()
	seq := func(from, to int) []int {
		var out []int
		for i := from; i < to; i++ {
			out = append(out, i)
		}
		return out
	}
	regions := []Region{{Parent: -1, Members: seq(0, 100)}, {Parent: -1, Members: seq(100, 200)}, {Parent: -1, Members: seq(200, 300)}}
	old := []Old{
		{ID: a, Members: seq(5, 90)},
		// A third of the second region: too little for an ordinary one, enough
		// for one a person named.
		{ID: b, Members: seq(100, 133)},
		{ID: c, Members: seq(200, 233), Corrected: true},
	}
	Match(regions, old, 300, newID)
	if regions[0].ID != a || regions[2].ID != c {
		t.Errorf("identities %v, %v", regions[0].ID, regions[2].ID)
	}
	if regions[1].ID == b || regions[1].ID.IsZero() {
		t.Errorf("second region is %v", regions[1].ID)
	}
	// A region and its only large child overlap one old region: the better one
	// takes it, once.
	nested := []Region{{Parent: -1, Members: seq(0, 100)}, {Parent: 0, Level: 1, Members: seq(0, 80)}}
	Match(nested, []Old{{ID: a, Members: seq(0, 82)}}, 100, newID)
	if nested[1].ID != a || nested[0].ID == a {
		t.Errorf("nested identities %v, %v", nested[0].ID, nested[1].ID)
	}
}

func TestShapeOf(t *testing.T) {
	points := make([]Point, 101)
	members := make([]int, len(points))
	for i := range points {
		points[i], members[i] = Point{0.4 + float64(i)*0.001, 0.5}, i
	}
	points[100] = Point{0.99, 0.01}
	s := ShapeOf(members, points)
	if math.Abs(s.Centre.X-0.45) > 0.002 || s.Centre.Y != 0.5 || s.Max.X > 0.51 || s.Min.Y != 0.5 {
		t.Errorf("shape %+v", s)
	}
}

func TestJoin(t *testing.T) {
	newID := counter()
	a, b := newID(), newID()
	p, region := Join([]Neighbour{
		{At: Point{0.2, 0.2}, Region: a, Distance2: 0.1}, {At: Point{0.22, 0.2}, Region: a, Distance2: 0.12},
		{At: Point{0.8, 0.8}, Region: b, Distance2: 0.9},
	})
	if region != a || math.Hypot(p.X-0.21, p.Y-0.2) > 0.1 {
		t.Errorf("joined %v in %v", p, region)
	}
}

// Pictures that want one place each get their own, as near to it as they can.
func TestGround(t *testing.T) {
	points := make([]Point, 0, 2500)
	for i := range 2500 {
		points = append(points, Point{0.2 + 0.6*float64(i%50)/50, 0.2 + 0.6*float64(i/50)/50})
	}
	g, want := NewGround(points), Point{0.5, 0.5}
	seen := map[Point]bool{}
	far := 0.0
	for range 400 {
		p := g.Take(want)
		if seen[p] || p.X < 0 || p.X > 1 || p.Y < 0 || p.Y > 1 {
			t.Fatalf("took %v", p)
		}
		seen[p] = true
		d := math.Hypot(p.X-want.X, p.Y-want.Y)
		if d < far-1e-9 {
			t.Fatalf("took %v at %.3f after one at %.3f", p, d, far)
		}
		far = d
	}
	if full := (&Ground{side: 1, taken: map[[2]int]bool{{0, 0}: true}}).Take(want); full != want {
		t.Errorf("a full map gives %v", full)
	}
}

// A stop ends the work at the next look at it.
func TestHalt(t *testing.T) {
	vectors, _ := collection(600, 64, 6, 3)
	small, stop := reduced(vectors), errors.New("stop")
	for _, after := range []int{0, 2, 5} {
		n := 0
		halt := func() error {
			if n++; n > after {
				return stop
			}
			return nil
		}
		if _, err := Divide(small, halt); !errors.Is(err, stop) {
			t.Errorf("Divide after %d: %v", after, err)
		}
		n = 0
		if _, err := Layout(small, Order(Deepest(nil, len(small))), make([]*Point, len(small)), halt); !errors.Is(err, stop) {
			t.Errorf("Layout after %d: %v", after, err)
		}
	}
}

func TestNext(t *testing.T) {
	now := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	on := State{Exists: true, SameSpace: true, ComputedAt: now.Add(-time.Hour), Computed: 1000, Arrived: 20, Waiting: 3}
	with := func(change func(*State)) State { s := on; change(&s); return s }
	for name, c := range map[string]struct {
		s    State
		want Step
	}{
		"nothing waits":          {with(func(s *State) { s.Waiting = 0; s.ComputedAt = now.Add(-maxAge) }), StepNone},
		"a few joined":           {on, StepJoin},
		"no map yet":             {State{Waiting: 1}, StepCompute},
		"few read again":         {with(func(s *State) { s.SameSpace = false; s.Reread = 0.5; s.Waiting = 500 }), StepNone},
		"read again":             {with(func(s *State) { s.SameSpace = false; s.Reread = 0.95 }), StepCompute},
		"no more read again":     {with(func(s *State) { s.SameSpace = false; s.Reread = 0.5; s.Rested = rest }), StepCompute},
		"grown by a tenth":       {with(func(s *State) { s.Arrived = 97 }), StepCompute},
		"grown, just computed":   {with(func(s *State) { s.Arrived = 97; s.ComputedAt = now.Add(-time.Minute) }), StepJoin},
		"one picture after long": {with(func(s *State) { s.Arrived, s.Waiting = 0, 1; s.ComputedAt = now.Add(-maxAge) }), StepCompute},
	} {
		if got := Next(c.s, now); got != c.want {
			t.Errorf("%s: step %d, want %d", name, got, c.want)
		}
	}
}

func BenchmarkMap(b *testing.B) {
	vectors, _ := collection(100_000, 768, 8, 11)
	b.ResetTimer()
	for range b.N {
		start := time.Now()
		small := make([][]float32, len(vectors))
		sample := make([][]float32, 0, MaxSample)
		for i := range MaxSample {
			sample = append(sample, vectors[i*len(vectors)/MaxSample])
		}
		basis := FitBasis(sample)
		b.Logf("basis %v", time.Since(start))
		for i, v := range vectors {
			small[i] = basis.Reduce(v)
		}
		b.Logf("reduced %v", time.Since(start))
		regions := divide(small)
		b.Logf("%d regions %v", len(regions), time.Since(start))
		_, _ = Layout(small, Order(Deepest(regions, len(small))), make([]*Point, len(small)), goOn)
		b.Logf("laid out %v", time.Since(start))
	}
}

// A picture like none of the regions is in none of them, and those that belong
// stay; inside a region it is in that one only.
func TestDivideLeavesOutWhatIsLikeNothing(t *testing.T) {
	m := photographed(1, 600, 8, 0, 0.125, 0.2, false)
	stray := photographed(2, 30, 30, 30, 0, 0.2, false)
	basis := FitBasis(m.vectors)
	var vectors [][]float32
	for _, v := range append(slices.Clone(m.vectors), stray.vectors...) {
		vectors = append(vectors, basis.Reduce(v))
	}
	regions, err := Divide(vectors, func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	in, kept, out := make([]int, len(vectors)), 0, 0
	for _, r := range regions {
		if r.Level == 0 {
			for _, p := range r.Members {
				in[p]++
			}
		} else if parent := regions[r.Parent].Members; slices.ContainsFunc(r.Members, func(p int) bool { return !slices.Contains(parent, p) }) {
			t.Errorf("a region holds pictures that the one around it does not")
		}
	}
	for p, n := range in {
		if p < 600 && n == 1 {
			kept++
		}
		if p >= 600 && n == 0 {
			out++
		}
	}
	if kept < 594 || out < 15 {
		t.Errorf("%d of 600 pictures kept, %d of 30 strays left out", kept, out)
	}
}

// A part that lies amid the others keeps its pictures: that the middle is near
// tells nothing there.
func TestOwnKeepsAPartAmidTheOthers(t *testing.T) {
	random := splitmix(1)
	var vectors [][]float32
	var parts [][]int
	for _, at := range [][2]float64{{0, 0}, {1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
		var part []int
		for range 100 {
			v := make([]float32, Dims)
			for i := range v {
				v[i] = float32(0.05 * random.normal())
			}
			v[0], v[1] = v[0]+float32(at[0]), v[1]+float32(at[1])
			part = append(part, len(vectors))
			vectors = append(vectors, v)
		}
		parts = append(parts, part)
	}
	for i, part := range own(vectors, parts) {
		if len(part) != 100 {
			t.Errorf("part %d keeps %d of 100 pictures", i, len(part))
		}
	}
}
