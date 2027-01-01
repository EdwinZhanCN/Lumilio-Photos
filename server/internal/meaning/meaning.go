// Package meaning is the model of the map of meaning (docs/DESIGN.md, "The map
// of meaning"): where each picture of a collection sits on a plane so that
// pictures with similar meaning sit together, and the regions the collection
// falls into. Its input is the stored Image Semantic Analysis vectors, and
// everything here is a pure function of its arguments: equal input gives an
// equal map on every machine, whatever its number of cores.
//
// A map is computed in four steps: the vectors are reduced to a few dimensions
// (Basis), the reduced vectors are divided into nested regions by bisecting
// k-means (Divide), a sample is laid out by the neighbours each picture has and
// the rest joins its nearest laid-out pictures (Layout), and the new regions
// take the identities of the old ones they overlap (Match). Between two
// computations a new picture is placed beside its nearest neighbours (Join), so
// the map does not reshuffle.
package meaning

import (
	"math"
	"time"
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
)

// State is what is known of a stored map when its next step is chosen.
type State struct {
	// Exists reports a stored map, and SameSpace that it was computed from the
	// vectors searched today (a reset index starts a new space).
	Exists, SameSpace bool
	ComputedAt        time.Time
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
	if !s.Exists || !s.SameSpace {
		return StepCompute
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
