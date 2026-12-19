package place

import (
	"errors"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/table/tabletest"
)

// The three state tables are compared with their machine files cell by cell
// (DESIGN 5.3).
func TestTablesConformToMachineFiles(t *testing.T) {
	t.Run("location-cluster-geocode", func(t *testing.T) { tabletest.Conform(t, ClusterTable) })
	t.Run("location-projection", func(t *testing.T) { tabletest.Conform(t, ProjectionTable) })
	t.Run("location-resolution-pipeline", func(t *testing.T) { tabletest.Conform(t, ResolutionTable) })
}

func TestNormalizeDefaultsAreStable(t *testing.T) {
	d := DefaultGeocoding()
	n, err := d.Normalize()
	if err != nil {
		t.Fatalf("defaults refused: %v", err)
	}
	if n != d {
		t.Fatalf("defaults are not canonical: %+v vs %+v", n, d)
	}
	if d.IsEnabled() {
		t.Fatal("the defaults enable geocoding")
	}
}

func TestNormalizeCanonicalises(t *testing.T) {
	n, err := Geocoding{
		Provider: " Nominatim ", NominatimEndpoint: " HTTPS://Example.ORG:8080/reverse ", Language: " EN-gb ", UserAgent: "  Me/1  ",
	}.Normalize()
	if err != nil {
		t.Fatal(err)
	}
	want := Geocoding{Provider: "nominatim", NominatimEndpoint: "https://example.org:8080/reverse", Language: "en-gb", UserAgent: "Me/1"}
	if n != want {
		t.Fatalf("got %+v want %+v", n, want)
	}
	if !n.IsEnabled() {
		t.Fatal("nominatim is enabled")
	}
}

// Every refusal is a value the old validator refused, so it wraps ErrInvalid
// (the settings update answered 400).
func TestNormalizeRefusals(t *testing.T) {
	base := func(f func(*Geocoding)) Geocoding {
		g := DefaultGeocoding()
		f(&g)
		return g
	}
	cases := map[string]Geocoding{
		"provider":       base(func(g *Geocoding) { g.Provider = "google" }),
		"empty provider": base(func(g *Geocoding) { g.Provider = "" }),
		"scheme":         base(func(g *Geocoding) { g.NominatimEndpoint = "ftp://example.org/x" }),
		"no host":        base(func(g *Geocoding) { g.NominatimEndpoint = "https:///x" }),
		"credentials":    base(func(g *Geocoding) { g.NominatimEndpoint = "https://u:p@example.org/x" }),
		"fragment":       base(func(g *Geocoding) { g.NominatimEndpoint = "https://example.org/x#f" }),
		"empty endpoint": base(func(g *Geocoding) { g.NominatimEndpoint = "  " }),
		"long endpoint": base(func(g *Geocoding) {
			g.NominatimEndpoint = "https://example.org/" + strings.Repeat("a", MaxEndpointBytes)
		}),
		"bad url":          base(func(g *Geocoding) { g.NominatimEndpoint = "https://exa mple.org/%zz" }),
		"empty language":   base(func(g *Geocoding) { g.Language = " " }),
		"language ctl":     base(func(g *Geocoding) { g.Language = "e\nn" }),
		"long language":    base(func(g *Geocoding) { g.Language = strings.Repeat("a", MaxLanguageBytes+1) }),
		"empty user agent": base(func(g *Geocoding) { g.UserAgent = "" }),
		"agent ctl":        base(func(g *Geocoding) { g.UserAgent = "a\x01b" }),
		"agent del":        base(func(g *Geocoding) { g.UserAgent = "a\x7fb" }),
		"long user agent":  base(func(g *Geocoding) { g.UserAgent = strings.Repeat("a", MaxUserAgentBytes+1) }),
	}
	for name, g := range cases {
		if _, err := g.Normalize(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
		if g.Validate() == nil {
			t.Errorf("%s: Validate accepted it", name)
		}
		if g.SourceKey() != "" {
			t.Errorf("%s: an invalid aggregate has a source key", name)
		}
	}
}

// The user agent changes the request, not the result's identity: it is not
// in the source key, and the provider, endpoint and language are.
func TestSourceKey(t *testing.T) {
	a := Geocoding{Provider: "nominatim", NominatimEndpoint: "https://example.org/r", Language: "en", UserAgent: "A"}
	b := a
	b.UserAgent = "B"
	if a.SourceKey() == "" || a.SourceKey() != b.SourceKey() {
		t.Fatal("the user agent is part of the source key")
	}
	for name, f := range map[string]func(*Geocoding){
		"provider": func(g *Geocoding) { g.Provider = "disabled" },
		"endpoint": func(g *Geocoding) { g.NominatimEndpoint = "https://example.org/other" },
		"language": func(g *Geocoding) { g.Language = "fr" },
	} {
		c := a
		f(&c)
		if c.SourceKey() == a.SourceKey() {
			t.Errorf("%s is not part of the source key", name)
		}
	}
	c := a
	c.Language = " EN "
	if c.SourceKey() != a.SourceKey() {
		t.Error("the source key is not over the normalized value")
	}
}

func TestPlaceKeyRoundTrip(t *testing.T) {
	key := EncodeKey("Kyoto", "Kyoto Prefecture", "Japan")
	got, err := DecodeKey(key)
	if err != nil {
		t.Fatal(err)
	}
	if got != (Key{"kyoto", "kyoto prefecture", "japan"}) {
		t.Fatalf("got %+v", got)
	}
	if EncodeKey(" KYOTO ", "kyoto prefecture", "JAPAN") != key {
		t.Error("the key is not over the folded parts")
	}
	// The recorded key of the contract's example.
	if want := "eyJuIjoia3lvdG8iLCJyIjoia3lvdG8iLCJjIjoiamFwYW4ifQ"; EncodeKey("Kyoto", "Kyoto", "Japan") != want {
		t.Errorf("key %s", EncodeKey("Kyoto", "Kyoto", "Japan"))
	}
	for _, bad := range []string{"not-valid-base64!", EncodeKey("", "r", "c"), "e30" /* {} */, "bm90IGpzb24" /* not json */} {
		if _, err := DecodeKey(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestSummaryOfOmitsRepeatedNames(t *testing.T) {
	k, r, c := SummaryOf("Kyoto", "Kyoto", "Japan")
	if r != nil || c == nil || *c != "Japan" || k != EncodeKey("Kyoto", "Kyoto", "Japan") {
		t.Fatalf("%v %v %v", k, r, c)
	}
	_, r, c = SummaryOf("Tokyo", "", "")
	if r != nil || c != nil {
		t.Fatal("empty region and country are left out")
	}
	_, r, c = SummaryOf("Paris", "Texas", "paris")
	if r == nil || *r != "Texas" || c != nil {
		t.Fatal("a country equal to the name ignoring case is left out")
	}
}

func TestPlacesPage(t *testing.T) {
	for _, c := range []struct{ in, out, off, wantOff int }{
		{0, 100, -3, 0}, {-1, 100, 5, 5}, {1, 1, 0, 0}, {500, 500, 7, 7}, {501, 100, 0, 0},
	} {
		l, o := PlacesPage(c.in, c.off)
		if l != c.out || o != c.wantOff {
			t.Errorf("PlacesPage(%d, %d) = %d, %d", c.in, c.off, l, o)
		}
	}
}

func TestRetryDelay(t *testing.T) {
	for _, c := range []struct {
		attempt int64
		after   time.Duration
		want    time.Duration
	}{
		{1, 0, 5 * time.Second}, {2, 0, 10 * time.Second}, {3, 0, 20 * time.Second}, {4, 0, 40 * time.Second},
		{5, 0, 80 * time.Second}, {6, 0, 160 * time.Second}, {7, 0, 300 * time.Second}, {8, 0, 300 * time.Second},
		{50, 0, 5 * time.Minute}, {1, 30 * time.Second, 30 * time.Second}, {1, 2 * time.Second, 5 * time.Second},
		{3, 3 * time.Hour, time.Hour}, {0, 0, 5 * time.Second},
	} {
		if got := RetryDelay(c.attempt, c.after); got != c.want {
			t.Errorf("RetryDelay(%d, %v) = %v, want %v", c.attempt, c.after, got, c.want)
		}
	}
}

// The delay never decreases with the attempt and is always within 5 s and 1 h.
func TestRetryDelayIsMonotoneAndBounded(t *testing.T) {
	prev := time.Duration(0)
	for a := int64(1); a < 40; a++ {
		d := RetryDelay(a, 0)
		if d < prev || d < 5*time.Second || d > time.Hour {
			t.Fatalf("attempt %d: %v after %v", a, d, prev)
		}
		prev = d
	}
}

func TestProviderFailure(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	ev, next := ProviderFailure(1, &ProviderError{Retryable: true}, now)
	if ev != ClusterOnProviderRetryable || !next.Equal(now.Add(5*time.Second)) {
		t.Errorf("retryable: %v %v", ev, next)
	}
	ev, next = ProviderFailure(3, &ProviderError{Retryable: true, RetryAfter: time.Minute}, now)
	if ev != ClusterOnProviderRetryable || !next.Equal(now.Add(time.Minute)) {
		t.Errorf("retry-after: %v %v", ev, next)
	}
	if ev, next = ProviderFailure(1, &ProviderError{}, now); ev != ClusterOnProviderFatal || !next.IsZero() {
		t.Errorf("non-retryable: %v %v", ev, next)
	}
	if ev, _ = ProviderFailure(MaxProviderAttempts-1, &ProviderError{Retryable: true}, now); ev != ClusterOnProviderRetryable {
		t.Error("the seventh attempt still retries")
	}
	if ev, _ = ProviderFailure(MaxProviderAttempts, &ProviderError{Retryable: true}, now); ev != ClusterOnProviderFatal {
		t.Error("the eighth attempt is fatal")
	}
}

func TestNextSlot(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	at, after := NextSlot(t0, time.Time{})
	if !at.Equal(t0) || !after.Equal(t0.Add(time.Second)) {
		t.Errorf("first: %v %v", at, after)
	}
	at, after = NextSlot(t0, after)
	if !at.Equal(t0.Add(time.Second)) || !after.Equal(t0.Add(2*time.Second)) {
		t.Errorf("second: %v %v", at, after)
	}
	at, _ = NextSlot(t0.Add(time.Hour), after)
	if !at.Equal(t0.Add(time.Hour)) {
		t.Errorf("late: %v", at)
	}
}
