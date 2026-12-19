package browse

import (
	"fmt"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/id"
)

var now = time.Date(2026, 2, 10, 12, 0, 0, 0, time.UTC)

func photo(n uint64, taken time.Time, w, h int64, specific string) Photo {
	p := Photo{ID: id.Nth(n), Type: "PHOTO", Width: &w, Height: &h, UploadTime: now, Specific: specific}
	if !taken.IsZero() {
		p.TakenTime = &taken
	}
	return p
}

func library(rng *rng, n int) []Photo {
	out := make([]Photo, 0, n)
	cameras := []string{"", `{"camera_model":"Canon R5","lens_model":"RF 50","f_number":1.8}`, `{"camera_model":"canon r5"}`, `{"camera_model":"Sony A7"}`, `not json`}
	sizes := [][2]int64{{4000, 3000}, {3000, 4000}, {3000, 3000}, {6000, 4000}}
	for i := 0; i < n; i++ {
		sz := sizes[rng.Intn(len(sizes))]
		taken := time.Date(2025, 6, 1+rng.Intn(10), rng.Intn(24), 0, 0, 0, time.UTC)
		p := photo(uint64(i+1), taken, sz[0], sz[1], cameras[rng.Intn(len(cameras))])
		if rng.Intn(4) == 0 {
			r := int64(rng.Intn(6))
			p.Rating = &r
		}
		p.Liked = rng.Intn(5) == 0
		out = append(out, p)
	}
	return out
}

func TestSelectFeaturedEmptyAndBounds(t *testing.T) {
	if got := SelectFeatured(nil, FeaturedOptions{Count: 3, Seed: "s", Now: now}); got == nil || len(got) != 0 {
		t.Errorf("no candidates = %v", got)
	}
	cands := library(newRng(1), 5)
	if got := SelectFeatured(cands, FeaturedOptions{Seed: "s", Now: now}); len(got) != 5 {
		t.Errorf("the default count of 8 over 5 candidates = %d", len(got))
	}
	if got := SelectFeatured(cands, FeaturedOptions{Count: 2, Seed: "s", Now: now}); len(got) != 2 {
		t.Errorf("count 2 = %d", len(got))
	}
	if got := SelectFeatured(cands, FeaturedOptions{Count: 99, Seed: "s", Now: now}); len(got) != 5 {
		t.Errorf("count 99 = %d", len(got))
	}
}

// For any library, seed and count: the same call gives the same ids, no id
// twice, only candidates, never more than count, and as many as the caps and
// the fill allow (which is count, unless there are fewer candidates).
func TestSelectFeaturedProperties(t *testing.T) {
	rng := newRng(3)
	for round := 0; round < 150; round++ {
		cands := library(rng, 1+rng.Intn(60))
		if round%5 == 0 && len(cands) > 2 {
			cands = append(cands, cands[0], cands[1]) // a duplicate is one candidate
		}
		unique := map[id.ID]bool{}
		for _, c := range cands {
			unique[c.ID] = true
		}
		opt := FeaturedOptions{Count: 1 + rng.Intn(24), Seed: fmt.Sprintf("seed-%d", rng.Intn(4)), Now: now}
		got := SelectFeatured(cands, opt)
		again := SelectFeatured(cands, opt)
		if len(got) != len(again) {
			t.Fatalf("round %d: not deterministic", round)
		}
		seen := map[id.ID]bool{}
		for i, g := range got {
			if g != again[i] {
				t.Fatalf("round %d: not deterministic at %d", round, i)
			}
			if seen[g] || !unique[g] {
				t.Fatalf("round %d: %v twice or not a candidate", round, g)
			}
			seen[g] = true
		}
		want := opt.Count
		if want > len(unique) {
			want = len(unique)
		}
		if len(got) != want {
			t.Fatalf("round %d: %d chosen, want %d (of %d candidates)", round, len(got), want, len(unique))
		}
	}
}

// While the caps can be met, they are: with enough days, cameras and aspects, no
// capture day holds more than two of the first picks.
func TestSelectFeaturedCapsPerDay(t *testing.T) {
	rng := newRng(5)
	for round := 0; round < 100; round++ {
		var cands []Photo
		for i := 0; i < 40; i++ {
			cands = append(cands, photo(uint64(i+1), time.Date(2025, 3, 1+i%10, 9, 0, 0, 0, time.UTC), 4000, 3000, ""))
		}
		got := SelectFeatured(cands, FeaturedOptions{Count: 4, Seed: fmt.Sprint(rng.Int()), Now: now})
		byID := map[id.ID]Photo{}
		for _, c := range cands {
			byID[c.ID] = c
		}
		perDay := map[string]int{}
		for _, g := range got {
			perDay[byID[g].TakenTime.Format("2006-01-02")]++
		}
		for day, n := range perDay {
			if n > 2 {
				t.Fatalf("round %d: %d photos of %s: %v", round, n, day, got)
			}
		}
	}
}

// Too tight a cap is filled by rank: three photos of one day, count three.
func TestSelectFeaturedFillsWhenCapsAreTight(t *testing.T) {
	day := time.Date(2025, 3, 1, 9, 0, 0, 0, time.UTC)
	cands := []Photo{photo(1, day, 100, 100, ""), photo(2, day, 100, 100, ""), photo(3, day, 100, 100, "")}
	if got := SelectFeatured(cands, FeaturedOptions{Count: 3, Seed: "x", Now: now}); len(got) != 3 {
		t.Errorf("fallback = %v", got)
	}
	if got := SelectFeatured(cands, FeaturedOptions{Count: 3, MaxPerDay: 1, Seed: "x", Now: now}); len(got) != 3 {
		t.Errorf("fallback with one a day = %v", got)
	}
}

func TestSelectFeaturedSeedAndWeight(t *testing.T) {
	cands := library(newRng(9), 40)
	a := SelectFeatured(cands, FeaturedOptions{Count: 8, Seed: "alpha", Now: now})
	b := SelectFeatured(cands, FeaturedOptions{Count: 8, Seed: "beta", Now: now})
	same := true
	for i := range a {
		same = same && a[i] == b[i]
	}
	if same {
		t.Error("two seeds picked the same eight in the same order")
	}
	// A blank seed is the day of now.
	x := SelectFeatured(cands, FeaturedOptions{Count: 8, Seed: "  ", Now: now})
	y := SelectFeatured(cands, FeaturedOptions{Count: 8, Seed: "2026-02-10", Now: now})
	for i := range x {
		if x[i] != y[i] {
			t.Fatal("a blank seed is not the date of now")
		}
	}
	// Quality moves the weight: a rated, liked, sharp, located photo outweighs a bare one.
	bare := photo(1, time.Time{}, 0, 0, "")
	bare.Width, bare.Height = nil, nil
	rating := int64(5)
	rich := photo(2, now.AddDate(0, 0, -1), 6000, 4000, `{"camera_model":"X","lens_model":"Y","exposure_time":"1/100","f_number":2}`)
	rich.Rating, rich.Liked = &rating, true
	lat, lon := 48.8, 2.3
	rich.Latitude, rich.Longitude = &lat, &lon
	if wb, wr := featureWeight(bare, photoMeta{}, now), featureWeight(rich, decodePhoto(rich), now); !(wr > wb) || wb < 0.05 || wr > 1 {
		t.Errorf("weights bare %v rich %v", wb, wr)
	}
	// (0, 0) is no location.
	zero := 0.0
	rich.Latitude, rich.Longitude = &zero, &zero
	if validGPS(rich) {
		t.Error("(0,0) is a location")
	}
	// Only photos have metadata worth reading.
	v := photo(3, now, 1, 1, `{"camera_model":"X"}`)
	v.Type = "VIDEO"
	if m := decodePhoto(v); m.CameraModel != "" {
		t.Errorf("a video's camera = %q", m.CameraModel)
	}
}

func TestDeterministicUnit(t *testing.T) {
	for i := 0; i < 500; i++ {
		u := deterministicUnit(fmt.Sprint(i), id.Nth(uint64(i)+1).String())
		if !(u > 0 && u < 1) {
			t.Fatalf("unit %v", u)
		}
	}
	if deterministicUnit("a", "b") != deterministicUnit("a", "b") {
		t.Error("not a function")
	}
}
