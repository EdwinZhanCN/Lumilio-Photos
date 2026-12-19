package browse

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"math"
	"sort"
	"strings"
	"time"

	"lumilio.dev/server/internal/kernel/id"
)

// FeaturedStrategy names the selection in the response.
const FeaturedStrategy = "weighted_aes_v1"

const (
	defaultFeaturedCount        = 8
	defaultFeaturedMaxPerDay    = 2
	defaultFeaturedMaxPerCamera = 3
	defaultFeaturedMaxPerAspect = 4
)

// Photo is what the selection reads of a candidate Asset.
type Photo struct {
	ID            id.ID
	Type          string // PHOTO, VIDEO or AUDIO
	Width, Height *int64
	Rating        *int64
	Liked         bool
	TakenTime     *time.Time
	UploadTime    time.Time
	Latitude      *float64
	Longitude     *float64
	// Specific is the type-specific metadata document, "" for none.
	Specific string
}

// FeaturedOptions configures the selection. A zero Max is its default. Now is
// the instant the recency of a photo is measured from; the caller gives it from
// its clock, and a blank seed is its date.
type FeaturedOptions struct {
	Count        int
	Seed         string
	Now          time.Time
	MaxPerDay    int
	MaxPerCamera int
	MaxPerAspect int
}

type photoMeta struct {
	CameraModel  string  `json:"camera_model"`
	LensModel    string  `json:"lens_model"`
	ExposureTime string  `json:"exposure_time"`
	FNumber      float32 `json:"f_number"`
}

type candidate struct {
	photo        Photo
	id           string
	aesKey       float64
	dayBucket    string
	cameraBucket string
	aspectBucket string
}

// SelectFeatured chooses a small featured subset: a quality and recency weight
// per photo, a deterministic weighted-sampling key from the seed and the
// photo's id (A-ES), the caps per day, camera and aspect, and a fill by rank
// when the caps leave slots (legacy: assets.SelectFeaturedPhotos). The result
// is the chosen photos' ids in order. The same candidates, seed and options
// give the same answer.
func SelectFeatured(candidates []Photo, opt FeaturedOptions) []id.ID {
	if len(candidates) == 0 {
		return []id.ID{}
	}
	count := opt.Count
	if count <= 0 {
		count = defaultFeaturedCount
	}
	if count > len(candidates) {
		count = len(candidates)
	}
	maxDay, maxCamera, maxAspect := opt.MaxPerDay, opt.MaxPerCamera, opt.MaxPerAspect
	if maxDay <= 0 {
		maxDay = defaultFeaturedMaxPerDay
	}
	if maxCamera <= 0 {
		maxCamera = defaultFeaturedMaxPerCamera
	}
	if maxAspect <= 0 {
		maxAspect = defaultFeaturedMaxPerAspect
	}
	now := opt.Now
	seed := strings.TrimSpace(opt.Seed)
	if seed == "" {
		seed = now.Format("2006-01-02")
	}

	seen := make(map[string]struct{}, len(candidates))
	ranked := make([]candidate, 0, len(candidates))
	for _, p := range candidates {
		key := p.ID.String()
		if p.ID.IsZero() {
			continue
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		meta := decodePhoto(p)
		weight := featureWeight(p, meta, now)
		ranked = append(ranked, candidate{
			photo: p, id: key,
			aesKey:       -math.Log(deterministicUnit(seed, key)) / weight,
			dayBucket:    dayBucket(p),
			cameraBucket: strings.ToLower(strings.TrimSpace(meta.CameraModel)),
			aspectBucket: aspectBucket(p),
		})
	}
	if len(ranked) == 0 {
		return []id.ID{}
	}
	if count > len(ranked) {
		count = len(ranked)
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].aesKey == ranked[j].aesKey {
			return ranked[i].id < ranked[j].id
		}
		return ranked[i].aesKey < ranked[j].aesKey
	})

	selected := make([]id.ID, 0, count)
	chosen := make(map[string]struct{}, count)
	days, cameras, aspects := map[string]int{}, map[string]int{}, map[string]int{}
	for _, c := range ranked {
		if len(selected) >= count {
			break
		}
		if c.dayBucket != "" && days[c.dayBucket] >= maxDay {
			continue
		}
		if c.cameraBucket != "" && cameras[c.cameraBucket] >= maxCamera {
			continue
		}
		if c.aspectBucket != "" && aspects[c.aspectBucket] >= maxAspect {
			continue
		}
		selected = append(selected, c.photo.ID)
		chosen[c.id] = struct{}{}
		if c.dayBucket != "" {
			days[c.dayBucket]++
		}
		if c.cameraBucket != "" {
			cameras[c.cameraBucket]++
		}
		if c.aspectBucket != "" {
			aspects[c.aspectBucket]++
		}
	}
	// Caps that are too tight leave slots: fill them by rank.
	for _, c := range ranked {
		if len(selected) >= count {
			break
		}
		if _, ok := chosen[c.id]; ok {
			continue
		}
		selected = append(selected, c.photo.ID)
		chosen[c.id] = struct{}{}
	}
	return selected
}

func featureWeight(p Photo, meta photoMeta, now time.Time) float64 {
	const minWeight = 0.05
	taken := takenOf(p)
	if taken.IsZero() {
		taken = now
	}
	daysOld := now.Sub(taken).Hours() / 24
	if daysOld < 0 {
		daysOld = 0
	}
	// Half-life recency: about 120 days.
	recency := math.Exp(-math.Ln2 * daysOld / 120.0)

	resolution := 0.0
	if p.Width != nil && p.Height != nil && *p.Width > 0 && *p.Height > 0 {
		megapixels := float64(*p.Width) * float64(*p.Height) / 1_000_000.0
		resolution = clamp01(megapixels / 24.0)
	}
	ratingNorm := 0.0
	if p.Rating != nil && *p.Rating > 0 {
		ratingNorm = clamp01(float64(*p.Rating) / 5.0)
	}
	likedNorm := 0.0
	if p.Liked {
		likedNorm = 1.0
	}
	richness := 0.0
	if p.TakenTime != nil {
		richness += 0.20
	}
	if strings.TrimSpace(meta.CameraModel) != "" {
		richness += 0.20
	}
	if strings.TrimSpace(meta.LensModel) != "" {
		richness += 0.15
	}
	if validGPS(p) {
		richness += 0.20
	}
	if strings.TrimSpace(meta.ExposureTime) != "" {
		richness += 0.10
	}
	if meta.FNumber > 0 {
		richness += 0.15
	}
	richness = clamp01(richness)

	quality := 0.45*ratingNorm + 0.20*likedNorm + 0.35*resolution
	score := 0.45*recency + 0.35*quality + 0.20*richness
	weight := minWeight + 0.95*clamp01(score)
	if math.IsNaN(weight) || math.IsInf(weight, 0) {
		return minWeight
	}
	return math.Max(weight, minWeight)
}

// deterministicUnit maps the seed and the id to (0, 1), the same on every run.
func deterministicUnit(seed, assetID string) float64 {
	sum := sha256.Sum256([]byte(seed + ":" + assetID))
	v := binary.BigEndian.Uint64(sum[:8])
	u := float64(v) / float64(^uint64(0))
	if u <= 0 {
		return 1e-12
	}
	if u >= 1 {
		return 1 - 1e-12
	}
	return u
}

func takenOf(p Photo) time.Time {
	if p.TakenTime != nil {
		return p.TakenTime.UTC()
	}
	if !p.UploadTime.IsZero() {
		return p.UploadTime.UTC()
	}
	return time.Time{}
}

func dayBucket(p Photo) string {
	t := takenOf(p)
	if t.IsZero() {
		return ""
	}
	return t.Format("2006-01-02")
}

func aspectBucket(p Photo) string {
	if p.Width == nil || p.Height == nil || *p.Width <= 0 || *p.Height <= 0 {
		return ""
	}
	ratio := float64(*p.Width) / float64(*p.Height)
	switch {
	case ratio >= 1.2:
		return "landscape"
	case ratio <= 0.85:
		return "portrait"
	}
	return "squareish"
}

// decodePhoto reads a photo's metadata document; anything else, or a document
// that does not decode, is empty.
func decodePhoto(p Photo) photoMeta {
	if strings.ToUpper(p.Type) != "PHOTO" || p.Specific == "" {
		return photoMeta{}
	}
	var m photoMeta
	if err := json.Unmarshal([]byte(p.Specific), &m); err != nil {
		return photoMeta{}
	}
	return m
}

func clamp01(v float64) float64 {
	switch {
	case v < 0:
		return 0
	case v > 1:
		return 1
	}
	return v
}

// validGPS treats (0,0) as unknown or noisy metadata.
func validGPS(p Photo) bool {
	if p.Latitude == nil || p.Longitude == nil {
		return false
	}
	lat, lon := *p.Latitude, *p.Longitude
	if math.IsNaN(lat) || math.IsInf(lat, 0) || math.IsNaN(lon) || math.IsInf(lon, 0) {
		return false
	}
	return !(lat == 0 && lon == 0)
}
