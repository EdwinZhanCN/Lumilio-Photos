package meaning

import (
	"hash/fnv"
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
// did not hold.
func Layout(vectors [][]float32, order []int, old []*Point) []Point {
	n := len(vectors)
	points := make([]Point, n)
	switch n {
	case 0:
		return points
	case 1:
		if old[0] != nil {
			return []Point{*old[0]}
		}
		return []Point{{0.5, 0.5}}
	}
	sample := order
	if n > MaxSample {
		sample = make([]int, MaxSample)
		for i := range sample {
			sample[i] = order[i*n/MaxSample]
		}
	}
	laid, ease, later := start(vectors, sample, old)
	settle(laid, ease, graph(vectors, sample))
	placed := make([]bool, n)
	for i, m := range sample {
		points[m], placed[m] = laid[i], true
	}
	inChunks(n, func(_, from, to int) {
		for m := from; m < to; m++ {
			if !placed[m] {
				near := nearest(vectors, sample, vectors[m], beside, -1)
				points[m] = between(near, func(i int) Point { return laid[i] })
			}
		}
	})
	if later {
		align(points, old)
	}
	fit(points, later)
	return spread(points)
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
		d := distance2(vectors[m], v)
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
func graph(vectors [][]float32, sample []int) []edge {
	k := min(neighbours, len(sample)-1)
	lists := make([][]near, len(sample))
	inChunks(len(sample), func(_, from, to int) {
		for i := from; i < to; i++ {
			lists[i] = nearest(vectors, sample, vectors[sample[i]], k, i)
		}
	})
	type key struct{ a, b int }
	at := make(map[key]int)
	var edges []edge
	for i, list := range lists {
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
	return edges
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
func settle(laid []Point, ease []float64, edges []edge) {
	rng := splitmix(3)
	limit := func(v float64) float64 { return min(4, max(-4, v)) }
	for round := range rounds {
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
func spread(points []Point) []Point {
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
		for i := range heads {
			heads[i] = -1
		}
		for i := n - 1; i >= 0; i-- {
			c := cell(points[i].Y)*cells + cell(points[i].X)
			links[i], heads[c] = heads[c], i
		}
		moved := make([]Point, n)
		inChunks(n, func(_, from, to int) {
			for i := from; i < to; i++ {
				p := points[i]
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
		})
		copy(points, moved)
	}
	return points
}

// Neighbour is a placed picture near a new one: its place, its deepest region
// and its squared distance in meaning.
type Neighbour struct {
	At        Point
	Region    id.ID
	Distance2 float64
}

// Join places a new picture beside its nearest neighbours on a map of n
// pictures, and in the region most of them are in. Its own identity decides
// which side it takes, so pictures of one moment do not land on one another.
func Join(asset id.ID, near []Neighbour, n int) (Point, id.ID) {
	if len(near) == 0 {
		return Point{0.5, 0.5}, id.ID{}
	}
	var x, y, total float64
	weight := make(map[id.ID]float64, len(near))
	region, best := id.ID{}, 0.0
	for _, o := range near {
		w := 1 / (max(0, o.Distance2) + 1e-3)
		x, y, total = x+w*o.At.X, y+w*o.At.Y, total+w
		weight[o.Region] += w
		if weight[o.Region] > best {
			region, best = o.Region, weight[o.Region]
		}
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(asset.String()))
	rng := splitmix(h.Sum64())
	angle, far := 2*math.Pi*rng.unit(), Spacing(n)*(0.35+0.3*rng.unit())
	return Point{clampUnit(x/total + far*math.Cos(angle)), clampUnit(y/total + far*math.Sin(angle))}, region
}
