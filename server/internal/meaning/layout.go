package meaning

import (
	"math"
	"sort"

	"lumilio.dev/server/internal/kernel/id"
)

// The layout's numbers. They follow UMAP: each picture is drawn to its nearest
// neighbours in meaning and pushed from pictures taken by chance.
const (
	neighbours = 15
	// beside is how many laid-out neighbours place a picture that is not laid
	// out itself.
	beside = 5
	// span is the side of the plane the layout works on; the map is scaled to
	// the unit square afterwards.
	span       = 20.0
	attraction = 1.58 // a of 1/(1+a·d²) for a minimum distance of 0.1
	// rounds is how long the layout moves. A picture that had a place on the map
	// before moves only hold of what a new one does, so the map stays as it was
	// while the new pictures find their places in it.
	rounds = 220
	hold   = 0.002
	// margin is the edge the map keeps free.
	margin = 0.04
)

// Layout places every picture: vectors are the reduced ones, order a listing of
// the pictures in which neighbours are of one region (the sample is taken
// evenly from it), and old the places of the map before, nil for a picture it
// did not hold. halt is asked now and then; its error ends the work.
func Layout(vectors [][]float32, order []int, old []*Point, halt func() error) ([]Point, error) {
	n := len(vectors)
	points := make([]Point, n)
	switch n {
	case 0:
		return points, nil
	case 1:
		if old[0] != nil {
			return []Point{*old[0]}, nil
		}
		return []Point{{0.5, 0.5}}, nil
	}
	sample := order
	if n > MaxSample {
		sample = make([]int, MaxSample)
		for i := range sample {
			sample[i] = order[i*n/MaxSample]
		}
	}
	laid, ease, later := start(vectors, sample, old)
	edges, err := graph(vectors, sample, halt)
	if err != nil {
		return nil, err
	}
	if err := settle(laid, ease, edges, halt); err != nil {
		return nil, err
	}
	placed := make([]bool, n)
	for i, m := range sample {
		points[m], placed[m] = laid[i], true
	}
	for m := range n {
		if placed[m] {
			continue
		}
		if err := now(m, halt); err != nil {
			return nil, err
		}
		near := nearest(vectors, sample, vectors[m], beside, -1)
		points[m] = between(near, func(i int) Point { return laid[i] })
	}
	if later {
		align(points, old)
	}
	fit(points, later)
	return spread(points, halt)
}

// now asks halt at every 256th step of a loop.
func now(step int, halt func() error) error {
	if step%256 != 0 {
		return nil
	}
	return halt()
}

// start is where the sample begins: the places of the map before when it held
// most of it, else the two directions of the largest spread. ease is how freely
// each picture moves from there.
func start(vectors [][]float32, sample []int, old []*Point) (laid []Point, ease []float64, later bool) {
	laid, ease = make([]Point, len(sample)), make([]float64, len(sample))
	for i := range ease {
		ease[i] = 1
	}
	known := make([]int, 0, len(sample))
	for i, m := range sample {
		if old[m] != nil {
			known = append(known, i)
		}
	}
	rng := splitmix(2)
	if len(known)*2 >= len(sample) {
		places := make([]int, len(known))
		for i, k := range known {
			places[i] = sample[k]
			laid[k], ease[k] = Point{old[sample[k]].X * span, old[sample[k]].Y * span}, hold
		}
		for i, m := range sample {
			if old[m] == nil {
				near := nearest(vectors, places, vectors[m], beside, -1)
				laid[i] = between(near, func(k int) Point { return laid[known[k]] })
			}
		}
		later = true
	} else {
		var widest float64
		for i, m := range sample {
			p := Point{}
			if len(vectors[m]) > 0 {
				p.X = float64(vectors[m][0])
			}
			if len(vectors[m]) > 1 {
				p.Y = float64(vectors[m][1])
			}
			laid[i] = p
			widest = max(widest, math.Abs(p.X), math.Abs(p.Y))
		}
		for i := range laid {
			if widest > 0 {
				laid[i].X, laid[i].Y = laid[i].X/widest*span/2, laid[i].Y/widest*span/2
			}
		}
	}
	// Two pictures in one place cannot be pushed apart.
	for i := range laid {
		laid[i].X += rng.normal() * 1e-3 * span
		laid[i].Y += rng.normal() * 1e-3 * span
	}
	return laid, ease, later
}

// near is a picture at a distance (squared).
type near struct {
	at int
	d2 float32
}

// nearest lists the k of among (indices into vectors) nearest to v, nearest
// first, as positions in among; skip is a position left out.
func nearest(vectors [][]float32, among []int, v []float32, k, skip int) []near {
	out := make([]near, 0, k+1)
	for i, m := range among {
		if i == skip {
			continue
		}
		o := vectors[m]
		// The first dimensions are the widest (Basis): most of the others are
		// too far by those alone.
		var d float32
		if len(v) > 8 {
			if d = distance2(o[:8], v[:8]); len(out) == k && d >= out[k-1].d2 {
				continue
			}
			d += distance2(o[8:], v[8:])
		} else {
			d = distance2(o, v)
		}
		if len(out) == k && d >= out[k-1].d2 {
			continue
		}
		at := sort.Search(len(out), func(j int) bool { return out[j].d2 > d })
		out = append(out, near{})
		copy(out[at+1:], out[at:])
		out[at] = near{i, d}
		if len(out) > k {
			out = out[:k]
		}
	}
	return out
}

// between is the place amid neighbours, the nearer ones counting more.
func between(near []near, place func(int) Point) Point {
	var x, y, total float64
	for _, n := range near {
		w := 1 / (float64(n.d2) + 1e-4)
		p := place(n.at)
		x, y, total = x+w*p.X, y+w*p.Y, total+w
	}
	if total == 0 {
		return Point{0.5, 0.5}
	}
	return Point{x / total, y / total}
}

// edge joins two neighbours with a weight in (0, 1].
type edge struct {
	a, b   int
	weight float64
}

// graph joins each picture of the sample to its nearest neighbours. Distances
// count relative to each picture's own surroundings, so a sparse region holds
// together as a dense one does.
func graph(vectors [][]float32, sample []int, halt func() error) ([]edge, error) {
	k := min(neighbours, len(sample)-1)
	type key struct{ a, b int }
	at := make(map[key]int)
	var edges []edge
	for i, m := range sample {
		if err := now(i, halt); err != nil {
			return nil, err
		}
		list := nearest(vectors, sample, vectors[m], k, i)
		closest := math.Sqrt(float64(list[0].d2))
		width := bandwidth(list, closest)
		for _, n := range list {
			w := math.Exp(-max(0, math.Sqrt(float64(n.d2))-closest) / width)
			a, b := min(i, n.at), max(i, n.at)
			if e, ok := at[key{a, b}]; ok {
				// Either may think the other near.
				edges[e].weight += w - edges[e].weight*w
				continue
			}
			at[key{a, b}] = len(edges)
			edges = append(edges, edge{a, b, w})
		}
	}
	return edges, nil
}

// bandwidth is the width at which the list's weights add up to log2 of its
// length.
func bandwidth(list []near, closest float64) float64 {
	want := math.Log2(float64(len(list)) + 1)
	low, high := 0.0, math.Inf(1)
	width := 1.0
	for range 48 {
		var sum float64
		for _, n := range list {
			sum += math.Exp(-max(0, math.Sqrt(float64(n.d2))-closest) / width)
		}
		if math.Abs(sum-want) < 1e-5 {
			break
		}
		if sum > want {
			high = width
			width = (low + high) / 2
		} else {
			low = width
			if math.IsInf(high, 1) {
				width *= 2
			} else {
				width = (low + high) / 2
			}
		}
	}
	return max(width, 1e-6)
}

// settle moves the sample along its edges for rounds, each step shorter than
// the one before.
func settle(laid []Point, ease []float64, edges []edge, halt func() error) error {
	rng := splitmix(3)
	limit := func(v float64) float64 { return min(4, max(-4, v)) }
	for round := range rounds {
		if err := halt(); err != nil {
			return err
		}
		step := 1 - float64(round)/rounds
		for _, e := range edges {
			if rng.unit() > e.weight {
				continue
			}
			a, b := &laid[e.a], &laid[e.b]
			ofA, ofB := step*ease[e.a], step*ease[e.b]
			dx, dy := a.X-b.X, a.Y-b.Y
			pull := -2 * attraction / (1 + attraction*(dx*dx+dy*dy))
			mx, my := limit(pull*dx), limit(pull*dy)
			a.X, a.Y, b.X, b.Y = a.X+mx*ofA, a.Y+my*ofA, b.X-mx*ofB, b.Y-my*ofB
			for range 5 {
				o := rng.intn(len(laid))
				if o == e.a || o == e.b {
					continue
				}
				dx, dy := a.X-laid[o].X, a.Y-laid[o].Y
				d2 := dx*dx + dy*dy
				push := 2 / ((0.001 + d2) * (1 + attraction*d2))
				a.X += limit(push*dx) * ofA
				a.Y += limit(push*dy) * ofA
			}
		}
	}
	return nil
}

// align turns, mirrors, scales and moves the points to lie as near as they can
// to their old places (an orthogonal Procrustes fit), so a computation does not
// turn the map around.
func align(points []Point, old []*Point) {
	var n, px, py, qx, qy float64
	for i, o := range old {
		if o == nil {
			continue
		}
		n++
		px, py, qx, qy = px+points[i].X, py+points[i].Y, qx+o.X, qy+o.Y
	}
	if n < 3 {
		return
	}
	px, py, qx, qy = px/n, py/n, qx/n, qy/n
	var xx, xy, yx, yy, size float64
	for i, o := range old {
		if o == nil {
			continue
		}
		ax, ay, bx, by := points[i].X-px, points[i].Y-py, o.X-qx, o.Y-qy
		xx, xy, yx, yy = xx+ax*bx, xy+ax*by, yx+ay*bx, yy+ay*by
		size += ax*ax + ay*ay
	}
	if size == 0 {
		return
	}
	// The best rotation, and the best rotation of the mirrored points.
	turn, mirrored := math.Hypot(xx+yy, xy-yx), math.Hypot(xx-yy, xy+yx)
	a, b, c, d := (xx+yy)/size, (xy-yx)/size, -(xy-yx)/size, (xx+yy)/size
	if mirrored > turn {
		a, b, c, d = (xx-yy)/size, (xy+yx)/size, (xy+yx)/size, -(xx-yy)/size
	}
	for i, p := range points {
		x, y := p.X-px, p.Y-py
		points[i] = Point{qx + a*x + c*y, qy + b*x + d*y}
	}
}

// fit brings the points into the unit square. A few outliers do not shrink the
// rest: they are held at the edge. An aligned map that already lies inside stays
// where it is.
func fit(points []Point, aligned bool) {
	xs, ys := make([]float64, len(points)), make([]float64, len(points))
	for i, p := range points {
		xs[i], ys[i] = p.X, p.Y
	}
	sort.Float64s(xs)
	sort.Float64s(ys)
	cut := len(points) / 400
	minX, maxX, minY, maxY := xs[cut], xs[len(xs)-1-cut], ys[cut], ys[len(ys)-1-cut]
	scale, cx, cy := 1.0, 0.5, 0.5
	if !aligned || minX < 0 || minY < 0 || maxX > 1 || maxY > 1 {
		if wide := max(maxX-minX, maxY-minY); wide > 0 {
			scale = (1 - 2*margin) / wide
		}
		cx, cy = (minX+maxX)/2, (minY+maxY)/2
	}
	for i, p := range points {
		points[i] = Point{
			min(1-margin/2, max(margin/2, 0.5+(p.X-cx)*scale)),
			min(1-margin/2, max(margin/2, 0.5+(p.Y-cy)*scale)),
		}
	}
}

// spread pushes pictures that lie on one another apart, a few rounds, so their
// tiles show; the map keeps its shape.
func spread(points []Point, halt func() error) ([]Point, error) {
	n := len(points)
	apart := 0.7 * Spacing(n)
	cells := int(1 / apart)
	cell := func(v float64) int { return min(cells-1, max(0, int(v*float64(cells)))) }
	rng := splitmix(4)
	for i := range points {
		points[i].X += rng.normal() * apart * 0.05
		points[i].Y += rng.normal() * apart * 0.05
	}
	heads := make([]int, cells*cells)
	links := make([]int, n)
	// A picture meets this many others of a cell: of a pile of thousands, as a
	// burst makes, a few are enough to push it out.
	const crowd = 12
	for range 24 {
		if err := halt(); err != nil {
			return nil, err
		}
		for i := range heads {
			heads[i] = -1
		}
		for i := n - 1; i >= 0; i-- {
			c := cell(points[i].Y)*cells + cell(points[i].X)
			links[i], heads[c] = heads[c], i
		}
		moved := make([]Point, n)
		for i, p := range points {
			cx, cy := cell(p.X), cell(p.Y)
			var x, y float64
			for row := max(0, cy-1); row <= min(cells-1, cy+1); row++ {
				for column := max(0, cx-1); column <= min(cells-1, cx+1); column++ {
					met := 0
					for o := heads[row*cells+column]; o >= 0 && met < crowd; o = links[o] {
						met++
						dx, dy := p.X-points[o].X, p.Y-points[o].Y
						d := math.Hypot(dx, dy)
						if o == i || d >= apart || d == 0 {
							continue
						}
						push := (apart - d) / 2 * 0.5
						x, y = x+dx/d*push, y+dy/d*push
					}
				}
			}
			// A crowded picture moves at most one place a round.
			if far := math.Hypot(x, y); far > apart {
				x, y = x/far*apart, y/far*apart
			}
			moved[i] = Point{clampUnit(p.X + x), clampUnit(p.Y + y)}
		}
		points = moved
	}
	return points, nil
}

// Neighbour is a placed picture near a new one: its place, its deepest region
// and its squared distance in meaning.
type Neighbour struct {
	At        Point
	Region    id.ID
	Distance2 float64
}

// Join is the region most of a new picture's nearest neighbours are in, and the
// place of the neighbour that lies amid the others: amid pictures, where the
// mean of two clusters would lie between them.
func Join(near []Neighbour) (Point, id.ID) {
	if len(near) == 0 {
		return Point{0.5, 0.5}, id.ID{}
	}
	weight := make(map[id.ID]float64, len(near))
	region, heaviest := id.ID{}, 0.0
	at, least := near[0].At, math.Inf(1)
	for _, o := range near {
		weight[o.Region] += nearness(o)
		if weight[o.Region] > heaviest {
			region, heaviest = o.Region, weight[o.Region]
		}
		var away float64
		for _, other := range near {
			away += nearness(other) * math.Hypot(o.At.X-other.At.X, o.At.Y-other.At.Y)
		}
		if away < least {
			at, least = o.At, away
		}
	}
	return at, region
}

func nearness(n Neighbour) float64 { return 1 / (max(0, n.Distance2) + 1e-3) }

// Ground is which places of a map are taken, so pictures that join it do not
// land on one another.
type Ground struct {
	side  int
	taken map[[2]int]bool
}

// NewGround is the ground of a map with pictures at points.
func NewGround(points []Point) *Ground {
	g := &Ground{side: max(1, int(1/(0.7*Spacing(len(points))))), taken: make(map[[2]int]bool, len(points))}
	for _, p := range points {
		g.taken[g.cell(p)] = true
	}
	return g
}

func (g *Ground) cell(p Point) [2]int {
	at := func(v float64) int { return min(g.side-1, int(clampUnit(v)*float64(g.side))) }
	return [2]int{at(p.X), at(p.Y)}
}

// Take gives a picture that wants to be at p the nearest free place, and p
// itself on a full map.
func (g *Ground) Take(p Point) Point {
	c := g.cell(p)
	size := 1 / float64(g.side)
	best, found := math.Inf(1), c
	// A place in a later ring can be nearer than a corner of this one, until the
	// ring itself is farther than the best.
	for ring := 0; ring < g.side && float64(ring-1)*size < best; ring++ {
		for x := c[0] - ring; x <= c[0]+ring; x++ {
			step := 2 * ring
			if x == c[0]-ring || x == c[0]+ring {
				step = 1
			}
			for y := c[1] - ring; y <= c[1]+ring; y += max(step, 1) {
				if x < 0 || y < 0 || x >= g.side || y >= g.side || g.taken[[2]int{x, y}] {
					continue
				}
				middle := Point{(float64(x) + 0.5) * size, (float64(y) + 0.5) * size}
				if d := math.Hypot(middle.X-p.X, middle.Y-p.Y); d < best {
					best, found = d, [2]int{x, y}
				}
			}
		}
	}
	if math.IsInf(best, 1) {
		return p
	}
	g.taken[found] = true
	return Point{(float64(found[0]) + 0.5) * size, (float64(found[1]) + 0.5) * size}
}
