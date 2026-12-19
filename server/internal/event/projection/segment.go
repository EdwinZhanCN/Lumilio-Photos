package projection

import (
	"fmt"
	"math"
	"sort"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/event"
	"lumilio.dev/server/internal/kernel/id"
)

// Coordinate is a point on the globe in degrees.
type Coordinate struct {
	Latitude, Longitude float64
}

// Candidate is one media item the projection places: the owner's complete
// eligible set is its input (INV-21), read in one snapshot.
type Candidate struct {
	Media      id.ID
	CapturedAt time.Time
	// Timezone is "+HH:MM" when the capture time came with an offset, else "".
	Timezone   string
	Coordinate *Coordinate
	// Stack is the zero id for a media item in no stack.
	Stack id.ID
	Kind  asset.MediaKind
}

// Segment is one run of candidates that becomes one event.
type Segment struct {
	Media      []id.ID
	Start, End time.Time
	Timezone   string
	Coordinate *Coordinate
	// Hard is the event an include constraint pins this segment to.
	Hard id.ID
	// Cover is the member the event shows unless the user chose another.
	Cover id.ID
}

type interval struct{ left, right int }

// SegmentCandidates is the events-v1 segmentation (legacy: segmenter.go). It is
// pure and deterministic: the same candidates and constraints give the same
// segments. A set of constraints that cannot all hold is refused with
// event.ErrConstraintConflict; the projection then stays pending and is tried again
// (B13).
func SegmentCandidates(input []Candidate, constraints []event.Constraint, policy Policy) ([]Segment, error) {
	items := append([]Candidate(nil), input...)
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].CapturedAt.Equal(items[j].CapturedAt) {
			return items[i].Media.String() < items[j].Media.String()
		}
		return items[i].CapturedAt.Before(items[j].CapturedAt)
	})
	index := make(map[id.ID]int, len(items))
	for i, item := range items {
		if _, exists := index[item.Media]; exists {
			return nil, fmt.Errorf("%w: duplicate media %s", event.ErrConstraintConflict, item.Media)
		}
		index[item.Media] = i
	}

	locked := make([]bool, max(0, len(items)-1))
	cannot := make([]bool, max(0, len(items)-1))
	includes := map[id.ID]id.ID{}
	excludes := map[id.ID]map[id.ID]bool{}
	for _, c := range constraints {
		left, ok := index[c.Left]
		if !ok {
			return nil, fmt.Errorf("%w: stale media %s", event.ErrConstraintConflict, c.Left)
		}
		switch c.Kind {
		case event.ConstraintInclude:
			if prior := includes[c.Left]; !prior.IsZero() && prior != c.Event {
				return nil, fmt.Errorf("%w: media included in two events", event.ErrConstraintConflict)
			}
			includes[c.Left] = c.Event
		case event.ConstraintExclude:
			if excludes[c.Event] == nil {
				excludes[c.Event] = map[id.ID]bool{}
			}
			excludes[c.Event][c.Left] = true
		case event.ConstraintMustLink, event.ConstraintCannotLink:
			right, ok := index[c.Right]
			if !ok || left == right {
				return nil, fmt.Errorf("%w: invalid pair", event.ErrConstraintConflict)
			}
			if left > right {
				left, right = right, left
			}
			if c.Kind == event.ConstraintMustLink {
				for edge := left; edge < right; edge++ {
					locked[edge] = true
				}
			} else {
				// A cannot-link is the boundary immediately before its right
				// endpoint.
				cannot[right-1] = true
			}
		default:
			return nil, fmt.Errorf("%w: unknown kind %q", event.ErrConstraintConflict, c.Kind)
		}
	}
	for edge := range cannot {
		if cannot[edge] && locked[edge] {
			return nil, fmt.Errorf("%w: cannot-link inside must-link span", event.ErrConstraintConflict)
		}
	}
	for ev, media := range excludes {
		for m := range media {
			if includes[m] == ev {
				return nil, fmt.Errorf("%w: include/exclude contradiction", event.ErrConstraintConflict)
			}
		}
	}

	// A stack locks the edges of its whole chronological span; an explicit
	// cannot-link stays authoritative.
	stackBounds := map[id.ID]interval{}
	for i, item := range items {
		if item.Stack.IsZero() {
			continue
		}
		b, ok := stackBounds[item.Stack]
		if !ok {
			stackBounds[item.Stack] = interval{i, i}
		} else {
			b.right = i
			stackBounds[item.Stack] = b
		}
	}
	for _, b := range stackBounds {
		for edge := b.left; edge < b.right; edge++ {
			if !cannot[edge] {
				locked[edge] = true
			}
		}
	}

	boundaries := make([]bool, len(locked))
	for edge := range boundaries {
		if cannot[edge] {
			boundaries[edge] = true
			continue
		}
		if locked[edge] {
			continue
		}
		boundaries[edge] = boundaryBetween(items[edge], items[edge+1], policy)
	}

	// The duration cap: in each oversized range the weakest unlocked edge
	// becomes a boundary, until none is oversized or none can be cut.
	for {
		changed := false
		start := 0
		for end := 0; end < len(items); end++ {
			if end+1 < len(items) && !boundaries[end] {
				continue
			}
			if items[end].CapturedAt.Sub(items[start].CapturedAt) > policy.MaxEventDuration {
				best := -1
				for edge := start; edge < end; edge++ {
					if locked[edge] || boundaries[edge] {
						continue
					}
					if best < 0 || weakerEdge(items, edge, best) {
						best = edge
					}
				}
				if best >= 0 {
					boundaries[best], changed = true, true
				}
			}
			start = end + 1
		}
		if !changed {
			break
		}
	}

	segments := buildSegments(items, boundaries)
	// Hard labels combine segments even when they are not contiguous.
	labelIndex := map[id.ID]int{}
	for i := 0; i < len(segments); {
		labels := map[id.ID]bool{}
		for _, m := range segments[i].Media {
			if label := includes[m]; !label.IsZero() {
				labels[label] = true
			}
		}
		if len(labels) > 1 {
			return nil, fmt.Errorf("%w: candidate has multiple include labels", event.ErrConstraintConflict)
		}
		var label id.ID
		for v := range labels {
			label = v
		}
		if label.IsZero() {
			i++
			continue
		}
		var retained, detached []id.ID
		for _, m := range segments[i].Media {
			if excludes[label][m] {
				detached = append(detached, m)
			} else {
				retained = append(retained, m)
			}
		}
		if len(detached) > 0 {
			if len(retained) == 0 {
				return nil, fmt.Errorf("%w: labelled candidate contains only excluded media", event.ErrConstraintConflict)
			}
			segments[i] = segmentFromIDs(retained, items)
			for _, m := range detached {
				segments = append(segments, segmentFromIDs([]id.ID{m}, items))
			}
		}
		segments[i].Hard = label
		if target, exists := labelIndex[label]; exists {
			segments[target] = mergeSegments(segments[target], segments[i], items)
			segments = append(segments[:i], segments[i+1:]...)
			continue
		}
		labelIndex[label] = i
		i++
	}
	return segments, nil
}

// boundaryBetween is the automatic decision for one unlocked edge.
func boundaryBetween(left, right Candidate, p Policy) bool {
	delta := right.CapturedAt.Sub(left.CapturedAt)
	if delta >= p.HardGap {
		return true
	}
	if left.Coordinate == nil || right.Coordinate == nil {
		return delta >= p.MissingLocationGap
	}
	distance := haversineMeters(*left.Coordinate, *right.Coordinate)
	if delta <= 0 && distance > p.NearbyMeters {
		return true
	}
	if delta > 0 && distance/(delta.Hours()*1000) > p.MaxTravelSpeedKPH {
		return true
	}
	if distance <= p.NearbyMeters {
		return delta >= p.NearbyGap
	}
	return delta >= p.StrongGap
}

func segmentFromIDs(ids []id.ID, all []Candidate) Segment {
	wanted := make(map[id.ID]bool, len(ids))
	for _, m := range ids {
		wanted[m] = true
	}
	selected := make([]Candidate, 0, len(ids))
	for _, item := range all {
		if wanted[item.Media] {
			selected = append(selected, item)
		}
	}
	return segmentFrom(selected)
}

func buildSegments(items []Candidate, boundaries []bool) []Segment {
	if len(items) == 0 {
		return nil
	}
	var result []Segment
	start := 0
	for end := range items {
		if end+1 < len(items) && !boundaries[end] {
			continue
		}
		result = append(result, segmentFrom(items[start:end+1]))
		start = end + 1
	}
	return result
}

func isVisual(k asset.MediaKind) bool { return k == "" || event.Eligible(k) }

func segmentFrom(items []Candidate) Segment {
	ids := make([]id.ID, len(items))
	var cover id.ID
	for i := range items {
		ids[i] = items[i].Media
		if cover.IsZero() && isVisual(items[i].Kind) {
			cover = items[i].Media
		}
	}
	if cover.IsZero() && len(ids) > 0 {
		cover = ids[0]
	}
	return Segment{
		Media:      ids,
		Start:      items[0].CapturedAt,
		End:        items[len(items)-1].CapturedAt,
		Timezone:   items[0].Timezone,
		Coordinate: sphericalCentroid(items),
		Cover:      cover,
	}
}

func mergeSegments(left, right Segment, all []Candidate) Segment {
	ids := append(append([]id.ID(nil), left.Media...), right.Media...)
	order := make(map[id.ID]int, len(all))
	for i := range all {
		order[all[i].Media] = i
	}
	sort.Slice(ids, func(i, j int) bool { return order[ids[i]] < order[ids[j]] })
	selected := make([]Candidate, 0, len(ids))
	for _, m := range ids {
		selected = append(selected, all[order[m]])
	}
	merged := segmentFrom(selected)
	merged.Hard = left.Hard
	return merged
}

func weakerEdge(items []Candidate, candidate, current int) bool {
	cg := items[candidate+1].CapturedAt.Sub(items[candidate].CapturedAt)
	ug := items[current+1].CapturedAt.Sub(items[current].CapturedAt)
	if cg != ug {
		return cg > ug
	}
	cd, ud := -1.0, -1.0
	if items[candidate].Coordinate != nil && items[candidate+1].Coordinate != nil {
		cd = haversineMeters(*items[candidate].Coordinate, *items[candidate+1].Coordinate)
	}
	if items[current].Coordinate != nil && items[current+1].Coordinate != nil {
		ud = haversineMeters(*items[current].Coordinate, *items[current+1].Coordinate)
	}
	if cd != ud {
		return cd > ud
	}
	if candidate != current {
		return candidate < current
	}
	return items[candidate+1].Media.String() < items[current+1].Media.String()
}

func haversineMeters(a, b Coordinate) float64 {
	const radius = 6371008.8
	lat1, lat2 := a.Latitude*math.Pi/180, b.Latitude*math.Pi/180
	dlat := (b.Latitude - a.Latitude) * math.Pi / 180
	dlon := (b.Longitude - a.Longitude) * math.Pi / 180
	v := math.Sin(dlat/2)*math.Sin(dlat/2) + math.Cos(lat1)*math.Cos(lat2)*math.Sin(dlon/2)*math.Sin(dlon/2)
	return radius * 2 * math.Atan2(math.Sqrt(v), math.Sqrt(1-v))
}

func sphericalCentroid(items []Candidate) *Coordinate {
	var x, y, z float64
	var n int
	for _, item := range items {
		if item.Coordinate == nil {
			continue
		}
		lat := item.Coordinate.Latitude * math.Pi / 180
		lon := item.Coordinate.Longitude * math.Pi / 180
		x += math.Cos(lat) * math.Cos(lon)
		y += math.Cos(lat) * math.Sin(lon)
		z += math.Sin(lat)
		n++
	}
	if n == 0 {
		return nil
	}
	lon := math.Atan2(y, x)
	lat := math.Atan2(z, math.Sqrt(x*x+y*y))
	return &Coordinate{Latitude: lat * 180 / math.Pi, Longitude: lon * 180 / math.Pi}
}
