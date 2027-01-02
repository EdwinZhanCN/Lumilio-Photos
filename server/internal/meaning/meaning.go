// Package meaning is the model of the map of meaning (docs/DESIGN.md, "The map
// of meaning"): where each picture of a collection sits on a plane so that
// pictures with similar meaning sit together, and the regions the collection
// falls into: its own clusters, never a fixed list of categories, which would
// give every collection the same map. Its input is the stored Image Semantic
// Analysis vectors, and everything here is a pure function of its arguments:
// equal input gives an equal map (of one processor architecture, whose rounding
// it shares).
// A picture that is like none of them is in no region.
// A region is named (Name) by what most of its pictures have and few of the
// others: the person's own words, a recognized species, or a concept of the
// vocabulary (package words). Nothing here is fitted to a collection or a model;
// a region that nothing tells apart has no name.
//
// A map is computed in four steps: the vectors are reduced to a few dimensions
// (Basis), the reduced vectors are divided into nested regions by bisecting
// k-means (Divide), a sample is laid out by the neighbours each picture has and
// the rest joins its nearest laid-out pictures (Layout), and the new regions
// take the identities of the old ones they overlap (Match). Between two
// computations a new picture takes the free place nearest its neighbours (Join,
// Ground), so the map does not reshuffle.
package meaning

import (
	"math"
	"strings"
	"time"

	"lumilio.dev/server/internal/kernel/id"
)

const (
	// Dims is how many dimensions the vectors are reduced to.
	Dims = 32
	// MaxSample bounds the vectors the reduction is fitted on and the pictures
	// the layout is computed over; a larger collection is sampled.
	MaxSample = 4096
	// MinRegions is the fewest pictures a collection is divided into regions
	// at: below it clusters are noise.
	MinRegions = 150
)

// Point is a place on the map. The map is the unit square.
type Point struct{ X, Y float64 }

// Growth says when a map is computed again.
const (
	// growth is the share of the computed pictures that has to have arrived
	// since, and maxAge how old a map with any arrival gets.
	growth = 0.1
	maxAge = 7 * 24 * time.Hour
	// MinInterval is the shortest time between two computations of one map.
	MinInterval = 2 * time.Minute
	// reread is the share of a map's pictures that are read again before a
	// reset index gives a new map, and rest how long no more have to have come
	// for it to be given with fewer: a map of the first few would forget where
	// everything was, and the person's corrections with it.
	reread = 0.9
	rest   = time.Hour
)

// State is what is known of a stored map when its next step is chosen.
type State struct {
	// Exists reports a stored map, and SameSpace that it was computed from the
	// vectors searched today (a reset index starts a new space).
	Exists, SameSpace bool
	ComputedAt        time.Time
	// Reread is the share of its pictures that have a vector in that space, and
	// Rested how long nothing more was read.
	Reread float64
	Rested time.Duration
	// Computed is how many pictures the last computation placed, Arrived how
	// many joined since, Waiting how many are read and not on the map.
	Computed, Arrived, Waiting int
}

// Step is what a map needs.
type Step int

// The steps: nothing, the waiting pictures placed beside their neighbours, or
// the whole map computed.
const (
	StepNone Step = iota
	StepJoin
	StepCompute
)

// Next is the step a map takes at now.
func Next(s State, now time.Time) Step {
	if s.Waiting == 0 {
		return StepNone
	}
	if !s.Exists {
		return StepCompute
	}
	if !s.SameSpace {
		if s.Reread >= reread || s.Rested >= rest {
			return StepCompute
		}
		return StepNone
	}
	age := now.Sub(s.ComputedAt)
	grown := float64(s.Arrived+s.Waiting) >= growth*float64(s.Computed)
	if (grown && age >= MinInterval) || age >= maxAge {
		return StepCompute
	}
	return StepJoin
}

// Spacing is the distance between two neighbours of an evenly filled map of n
// pictures.
func Spacing(n int) float64 { return 1 / math.Sqrt(float64(max(n, 16))) }

// Scale is how many steps a side of the map has where it is stored and served.
const Scale = 1_000_000

// Units is a coordinate in those steps.
func Units(v float64) int64 { return int64(math.Round(clampUnit(v) * Scale)) }

func clampUnit(v float64) float64 { return min(1, max(0, v)) }

// splitmix is a small seeded generator (SplitMix64): the sequence is part of
// this package, so a map does not change with the Go release.
type splitmix uint64

func (s *splitmix) next() uint64 {
	*s += 0x9e3779b97f4a7c15
	z := uint64(*s)
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

// unit is a number in [0, 1).
func (s *splitmix) unit() float64 { return float64(s.next()>>11) / (1 << 53) }

// intn is a number in [0, n).
func (s *splitmix) intn(n int) int { return int(s.next() % uint64(n)) }

// normal is a number of the standard normal distribution.
func (s *splitmix) normal() float64 {
	u := max(s.unit(), 1e-12)
	return math.Sqrt(-2*math.Log(u)) * math.Cos(2*math.Pi*s.unit())
}

// Head is a stored map without its contents.
type Head struct {
	// Space is the vector space it was computed from.
	Space      int64
	Revision   int64
	Computed   int
	LastSeq    int64
	ComputedAt time.Time
}

// Placed is a picture on a stored map.
type Placed struct {
	Asset id.ID
	At    Point
	// Region is its deepest region, zero for none.
	Region id.ID
	// Seq is zero for a picture the computation placed, and the place in the
	// line of arrivals for one that joined since.
	Seq int64
	// Color is the picture's average colour, "#rrggbb", empty while unknown.
	Color string
}

// Area is a stored region.
type Area struct {
	ID, Parent id.ID
	Level      int
	Shape
	// Centroid is the mean of its pictures' vectors, Size how many pictures the
	// computation gave it, and Title the name the Server gives it.
	Centroid []float32
	Size     int
	Title    Title
	// Custom is the name a person gave it, and Hidden whether they hid its name.
	Custom string
	Hidden bool
}

// Unread is a picture that has not been read yet.
type Unread struct {
	Asset id.ID
	Color string
}

// Found is what was found in one picture.
type Found struct {
	Name string
	// Region is its deepest region on the map, zero for none.
	Region  id.ID
	Faces   int
	Text    string
	Species []string
}

// Named is a picture with its name.
type Named struct {
	Asset id.ID
	Name  string
}

// MaxName is the longest name a region takes, in characters.
const MaxName = 60

// excerpt is how much of a picture's text is told.
const excerpt = 160

// Excerpt joins the texts read in a picture, cut to a line or two.
func Excerpt(texts []string) string {
	text := strings.Join(strings.Fields(strings.Join(texts, " ")), " ")
	if r := []rune(text); len(r) > excerpt {
		return strings.TrimSpace(string(r[:excerpt])) + "…"
	}
	return text
}
