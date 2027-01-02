package meaning

import (
	"math"
	"slices"
	"sort"

	"lumilio.dev/server/internal/kernel/id"
)

// The shape of the region tree: how many regions a level has, how few pictures a
// split puts in one (some of which own may leave out), and which share of a
// cluster's spread a split has to explain.
const (
	minTop, maxTop = 5, 9
	maxChildren    = 5
	minChild       = 20
	topGain        = 0.03
	childGain      = 0.08
	// Levels is how deep regions nest.
	Levels = 3
)

// Region is one cluster of a computed map.
type Region struct {
	// ID is the region's identity, which it keeps while it overlaps itself.
	ID id.ID
	// Parent is the index of the region around it, -1 for a top-level one; a
	// region's parent comes before it.
	Parent int
	Level  int
	// Members are the indices of its pictures, those of its children included,
	// ascending.
	Members []int
}

// Divide clusters reduced vectors into nested regions: five to nine top-level
// ones, as many as the collection's spread asks for, each divided again while
// that explains enough of it. A picture that is like none of the regions of a
// level is in none of them, and in the one around them only. Fewer than MinRegions
// pictures have no regions.
// halt is asked now and then; its error ends the work.
func Divide(vectors [][]float32, halt func() error) ([]Region, error) {
	if len(vectors) < MinRegions {
		return nil, nil
	}
	all := make([]int, len(vectors))
	for i := range all {
		all[i] = i
	}
	var out []Region
	add := func(members []int, parent, level int) int {
		out = append(out, Region{Parent: parent, Level: level, Members: members})
		return len(out) - 1
	}
	var open []int
	top, err := split(vectors, all, minTop, maxTop, max(minChild/2, len(vectors)/100), topGain, halt)
	if err != nil {
		return nil, err
	}
	for _, members := range own(vectors, top) {
		open = append(open, add(members, -1, 0))
	}
	for level := 1; level < Levels; level++ {
		var next []int
		for _, parent := range open {
			parts, err := split(vectors, out[parent].Members, 1, maxChildren, minChild, childGain, halt)
			if err != nil {
				return nil, err
			}
			if len(parts) < 2 {
				continue
			}
			for _, members := range own(vectors, parts) {
				next = append(next, add(members, parent, level))
			}
		}
		open = next
	}
	return out, nil
}

// own leaves out of each part the pictures that are of none of them: those nearer
// to the middle between the parts than to the centre of their own. A part that
// lies near the middle itself keeps all it has, since there that tells nothing;
// no other loses everything: in the mean its pictures are nearer to its centre
// than to any other place.
func own(vectors [][]float32, parts [][]int) [][]int {
	if len(parts) < 2 {
		return parts
	}
	centres := make([][]float32, len(parts))
	every := make([]int, len(parts))
	for i, members := range parts {
		centres[i], every[i] = centreOf(vectors, members), i
	}
	middle := centreOf(centres, every)
	away := make([]float64, len(parts))
	for i, c := range centres {
		away[i] = math.Sqrt(float64(distance2(c, middle)))
	}
	sorted := slices.Sorted(slices.Values(away))
	typical := sorted[len(sorted)/2]
	out := make([][]int, len(parts))
	for i, members := range parts {
		if away[i] < typical/2 {
			out[i] = members
			continue
		}
		for _, m := range members {
			if distance2(vectors[m], centres[i]) <= distance2(vectors[m], middle) {
				out[i] = append(out[i], m)
			}
		}
	}
	return out
}

// cluster is a part of a split, with the best way found to divide it.
type cluster struct {
	members []int
	// left and right are its two halves, nil when it is not divided further,
	// and gain is the spread the division explains.
	left, right []int
	gain        float64
}

// split divides members into low to high parts: the part whose division
// explains the most is divided next, while it explains at least gain of the
// whole spread or there are fewer than low parts. No part has fewer than least
// members.
func split(vectors [][]float32, members []int, low, high, least int, gain float64, halt func() error) ([][]int, error) {
	total := spreadOf(vectors, members)
	if total == 0 {
		return [][]int{members}, nil
	}
	parts := []cluster{halve(vectors, members, least)}
	for len(parts) < high {
		if err := halt(); err != nil {
			return nil, err
		}
		best := -1
		for i, p := range parts {
			if p.left != nil && (best < 0 || p.gain > parts[best].gain) {
				best = i
			}
		}
		if best < 0 || (len(parts) >= low && parts[best].gain < gain*total) {
			break
		}
		p := parts[best]
		parts[best] = halve(vectors, p.left, least)
		parts = append(parts, halve(vectors, p.right, least))
	}
	out := make([][]int, len(parts))
	for i, p := range parts {
		out[i] = p.members
	}
	sort.SliceStable(out, func(a, b int) bool {
		if len(out[a]) != len(out[b]) {
			return len(out[a]) > len(out[b])
		}
		return out[a][0] < out[b][0]
	})
	return out, nil
}

func centreOf(vectors [][]float32, members []int) []float32 {
	sum := make([]float64, len(vectors[members[0]]))
	for _, m := range members {
		for j, x := range vectors[m] {
			sum[j] += float64(x)
		}
	}
	centre := make([]float32, len(sum))
	for j := range centre {
		centre[j] = float32(sum[j] / float64(len(members)))
	}
	return centre
}

func spreadOf(vectors [][]float32, members []int) float64 {
	centre := centreOf(vectors, members)
	var total float64
	for _, m := range members {
		total += float64(distance2(vectors[m], centre))
	}
	return total
}

func farthest(vectors [][]float32, members []int, from []float32) int {
	best, at := float32(-1), members[0]
	for _, m := range members {
		if d := distance2(vectors[m], from); d > best {
			best, at = d, m
		}
	}
	return at
}

// halve is 2-means, started from the member farthest from the centre and the
// one farthest from it, so it needs no chance. A half under least members is
// no division.
func halve(vectors [][]float32, members []int, least int) cluster {
	c := cluster{members: members}
	if len(members) < 2*least || len(members) < 2 {
		return c
	}
	before := centreOf(vectors, members)
	a := vectors[farthest(vectors, members, before)]
	b := vectors[farthest(vectors, members, a)]
	side := make([]bool, len(members))
	for round := range 20 {
		moved := round == 0
		for i, m := range members {
			right := distance2(vectors[m], b) < distance2(vectors[m], a)
			if right != side[i] {
				side[i], moved = right, true
			}
		}
		c.left, c.right = nil, nil
		for i, m := range members {
			if side[i] {
				c.right = append(c.right, m)
			} else {
				c.left = append(c.left, m)
			}
		}
		if len(c.left) == 0 || len(c.right) == 0 || !moved {
			break
		}
		a, b = centreOf(vectors, c.left), centreOf(vectors, c.right)
	}
	if len(c.left) < least || len(c.right) < least {
		c.left, c.right = nil, nil
		return c
	}
	// The spread between the halves' centres is what the division explains.
	n, m := float64(len(c.left)), float64(len(c.right))
	c.gain = n * m / (n + m) * float64(distance2(a, b))
	return c
}

// Deepest is each picture's deepest region, -1 for none.
func Deepest(regions []Region, n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = -1
	}
	// A child comes after its parent, so the last region to claim a picture is
	// the deepest.
	for i, r := range regions {
		for _, m := range r.Members {
			out[m] = i
		}
	}
	return out
}

// Shape is where a region lies on the map.
type Shape struct {
	// Centre is where its name goes: the picture nearest the middle of its
	// pictures, so it is never outside the region.
	Centre Point
	// Min and Max are the box around all but its outliers.
	Min, Max Point
}

// ShapeOf is the shape of a region's pictures.
func ShapeOf(members []int, points []Point) Shape {
	xs, ys := make([]float64, len(members)), make([]float64, len(members))
	for i, m := range members {
		xs[i], ys[i] = points[m].X, points[m].Y
	}
	sort.Float64s(xs)
	sort.Float64s(ys)
	at := func(v []float64, share float64) float64 { return v[int(math.Round(share*float64(len(v)-1)))] }
	middle := Point{at(xs, 0.5), at(ys, 0.5)}
	s := Shape{Min: Point{at(xs, 0.02), at(ys, 0.02)}, Max: Point{at(xs, 0.98), at(ys, 0.98)}}
	best := math.Inf(1)
	for _, m := range members {
		p := points[m]
		if d := (p.X-middle.X)*(p.X-middle.X) + (p.Y-middle.Y)*(p.Y-middle.Y); d < best {
			best, s.Centre = d, p
		}
	}
	return s
}

// Old is a region of the map before this computation.
type Old struct {
	ID id.ID
	// Members are the indices, in the new collection, of the pictures it held,
	// those of its children included.
	Members []int
	// Corrected reports a name a person gave or hid: such a region is followed
	// further.
	Corrected bool
}

// The share of their union that two regions have in common to be the same one.
const (
	sameRegion      = 0.5
	sameIfCorrected = 0.25
)

// Match gives each new region the identity of the old region it overlaps the
// most, each old one once, the best overlap first, and a new identity
// otherwise: the name and the person's correction stay with the cluster.
func Match(regions []Region, old []Old, n int, newID func() id.ID) {
	type pair struct {
		region, old int
		share       float64
	}
	holds := make([][]int, n)
	for o, r := range old {
		for _, m := range r.Members {
			holds[m] = append(holds[m], o)
		}
	}
	var pairs []pair
	common := make([]int, len(old))
	for i, r := range regions {
		clear(common)
		for _, m := range r.Members {
			for _, o := range holds[m] {
				common[o]++
			}
		}
		for o, c := range common {
			if c == 0 {
				continue
			}
			share := float64(c) / float64(len(r.Members)+len(old[o].Members)-c)
			if share >= sameRegion || (old[o].Corrected && share >= sameIfCorrected) {
				pairs = append(pairs, pair{i, o, share})
			}
		}
	}
	sort.SliceStable(pairs, func(a, b int) bool { return pairs[a].share > pairs[b].share })
	taken := make([]bool, len(old))
	for _, p := range pairs {
		if taken[p.old] || !regions[p.region].ID.IsZero() {
			continue
		}
		taken[p.old] = true
		regions[p.region].ID = old[p.old].ID
	}
	for i := range regions {
		if regions[i].ID.IsZero() {
			regions[i].ID = newID()
		}
	}
}

// Order lists the pictures region by region, so an even sample of the listing
// holds every region by its size.
func Order(deepest []int) []int {
	order := make([]int, len(deepest))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return deepest[order[a]] < deepest[order[b]] })
	return order
}
