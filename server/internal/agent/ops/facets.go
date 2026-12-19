package ops

import (
	"math"
	"strconv"
	"time"

	"lumilio.dev/server/internal/agent"
	agentcompose "lumilio.dev/server/internal/agent/compose"
	"lumilio.dev/server/internal/album"
)

func albumIDOf(v int) album.ID { return album.ID(int64(v)) }

// Facets is the summary of a ref's members (legacy: ref.FacetSummary).
type Facets struct {
	Count                int            `json:"count"`
	DateRange            *DateRange     `json:"date_range,omitempty"`
	Histogram            []Bucket       `json:"histogram,omitempty"`
	HistogramGranularity string         `json:"histogram_granularity,omitempty"`
	Types                map[string]int `json:"types,omitempty"`
	TopPlaces            []NameCount    `json:"top_places,omitempty"`
	TopPeople            []NameCount    `json:"top_people,omitempty"`
	Cameras              []NameCount    `json:"cameras,omitempty"`
	FocalLengths         []NameCount    `json:"focal_lengths,omitempty"`
	Lenses               []NameCount    `json:"lenses,omitempty"`
	LikedCount           int            `json:"liked_count,omitempty"`
	RatingDist           []int          `json:"rating_dist,omitempty"`
	Quality              *QualityStats  `json:"quality,omitempty"`
}

// DateRange is the first and last instant of a ref, and the capture offset
// when it is not zero.
type DateRange struct {
	From          time.Time `json:"from"`
	To            time.Time `json:"to"`
	OffsetMinutes *int16    `json:"offset_minutes,omitempty"`
}

// Bucket is one histogram bucket.
type Bucket struct {
	Bucket string `json:"bucket"`
	Count  int    `json:"count"`
}

// NameCount is one named count.
type NameCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// QualityStats is the aesthetic-score distribution.
type QualityStats struct {
	Scored   int     `json:"scored"`
	Unscored int     `json:"unscored"`
	P25      float64 `json:"p25"`
	P50      float64 `json:"p50"`
	P75      float64 `json:"p75"`
	P90      float64 `json:"p90"`
}

// facetsOf is the old facets.Build (facets.go:21-150) over the blocks'
// answer: count is the ref's member count; an empty ref reads nothing.
func facetsOf(count int, read func() (agentcompose.FacetRead, error)) (Facets, error) {
	out := Facets{Count: count}
	if count == 0 {
		return out, nil
	}
	f, err := read()
	if err != nil {
		return Facets{}, err
	}
	return summarize(out, f), nil
}

// summarize is Build's arithmetic after the reads.
func summarize(out Facets, f agentcompose.FacetRead) Facets {
	out.LikedCount = int(f.Liked)
	if f.Dated {
		out.DateRange = &DateRange{From: f.From.UTC(), To: f.To.UTC()}
		if f.OffsetMinutes != 0 {
			o := int16(f.OffsetMinutes)
			out.DateRange.OffsetMinutes = &o
		}
	}
	out.HistogramGranularity = f.Granularity
	if f.Histogram.OK {
		out.Histogram = make([]Bucket, 0, len(f.Histogram.Rows))
		for _, b := range f.Histogram.Rows {
			out.Histogram = append(out.Histogram, Bucket{Bucket: b.Name, Count: int(b.Count)})
		}
	}
	if f.Types.OK && len(f.Types.Rows) > 0 {
		out.Types = make(map[string]int, len(f.Types.Rows))
		for _, t := range f.Types.Rows {
			out.Types[t.Name] = int(t.Count)
		}
	}
	out.TopPlaces = nameCounts(f.Places)
	out.TopPeople = nameCounts(f.People)
	out.Cameras = nameCounts(f.Cameras)
	out.FocalLengths = nameCounts(f.FocalLengths)
	out.Lenses = nameCounts(f.Lenses)
	out.RatingDist = ratingDist(f.Ratings)
	if q := f.Quality; q.OK && q.Scored > 0 {
		out.Quality = &QualityStats{Scored: int(q.Scored), Unscored: out.Count - int(q.Scored),
			P25: round1(q.P25), P50: round1(q.P50), P75: round1(q.P75), P90: round1(q.P90)}
	}
	return out
}

// nameCounts is toNameCounts: sanitized names, blanks dropped, nil when
// nothing is left or the block failed.
func nameCounts(f agentcompose.Facet) []NameCount {
	if !f.OK {
		return nil
	}
	out := make([]NameCount, 0, len(f.Rows))
	for _, r := range f.Rows {
		name := agent.SanitizeUserText(r.Name, agent.MaxFacetValueLen)
		if name == "" {
			continue
		}
		out = append(out, NameCount{Name: name, Count: int(r.Count)})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ratingDist is the six-slot distribution, kept only when a rating above
// zero has a count (facets.go:118-133).
func ratingDist(f agentcompose.Facet) []int {
	if !f.OK || len(f.Rows) == 0 {
		return nil
	}
	dist := make([]int, 6)
	nonZero := false
	for _, r := range f.Rows {
		rating, err := strconv.ParseInt(r.Name, 10, 64)
		if err != nil || rating < 0 || rating > 5 {
			continue
		}
		dist[rating] = int(r.Count)
		if rating > 0 && r.Count > 0 {
			nonZero = true
		}
	}
	if !nonZero {
		return nil
	}
	return dist
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
