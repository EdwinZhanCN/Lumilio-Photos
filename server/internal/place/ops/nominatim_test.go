package ops_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/place"
	"lumilio.dev/server/internal/place/ops"
)

func provider(t *testing.T, h http.HandlerFunc) (*ops.Nominatim, place.Geocoding, wait.Deadline, *clock.Fake) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	g := place.Geocoding{Provider: "nominatim", NominatimEndpoint: srv.URL + "/reverse?extra=1", Language: "fr", UserAgent: "Test/1"}
	return ops.NewNominatim(clk), g, wait.DeliveryProjection.Start(clk), clk
}

func asProviderError(t *testing.T, err error) *place.ProviderError {
	t.Helper()
	var pe *place.ProviderError
	if !errors.As(err, &pe) {
		t.Fatalf("not a provider error: %v", err)
	}
	return pe
}

func TestNominatimAnswer(t *testing.T) {
	var got *http.Request
	n, g, dl, _ := provider(t, func(w http.ResponseWriter, r *http.Request) {
		got = r
		_, _ = w.Write([]byte(`{"display_name":"Tour Eiffel, Paris","name":"Tour Eiffel","address":{"country":"France","province":"Ile","town":"Paris","state":" ","county":"x"}}`))
	})
	res, err := n.Reverse(dl, g, 48.8584, 2.2945)
	if err != nil {
		t.Fatal(err)
	}
	if res.Label != "Tour Eiffel, Paris" || res.Country != "France" || res.Region != "Ile" || res.City != "Paris" || !strings.Contains(string(res.Raw), "display_name") {
		t.Errorf("result %+v", res)
	}
	q := got.URL.Query()
	for k, v := range map[string]string{"format": "jsonv2", "lat": "48.85840000", "lon": "2.29450000", "zoom": "14", "addressdetails": "1", "accept-language": "fr", "extra": "1"} {
		if q.Get(k) != v {
			t.Errorf("query %s = %q, want %q", k, q.Get(k), v)
		}
	}
	if got.Header.Get("User-Agent") != "Test/1" {
		t.Errorf("user agent %q", got.Header.Get("User-Agent"))
	}
	// The name falls back to the place's own name; empty fields are empty.
	n, g, dl, _ = provider(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"name":"Somewhere"}`)) })
	if res, err = n.Reverse(dl, g, 1, 2); err != nil || res.Label != "Somewhere" || res.City != "" {
		t.Errorf("%+v %v", res, err)
	}
}

func TestNominatimFailures(t *testing.T) {
	for _, c := range []struct {
		name      string
		h         http.HandlerFunc
		retryable bool
		after     time.Duration
		status    int
	}{
		{"too many requests", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", "120")
			w.WriteHeader(http.StatusTooManyRequests)
		}, true, 2 * time.Minute, 429},
		{"retry-after capped", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", "999999")
			w.WriteHeader(http.StatusServiceUnavailable)
		}, true, time.Hour, 503},
		{"retry-after date", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", "Thu, 01 Jan 2026 00:05:00 GMT")
			w.WriteHeader(http.StatusBadGateway)
		}, true, 5 * time.Minute, 502},
		{"retry-after nonsense", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", "soon")
			w.WriteHeader(http.StatusInternalServerError)
		}, true, 0, 500},
		{"not found", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNotFound) }, false, 0, 404},
		{"forbidden", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) }, false, 0, 403},
		{"not json", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("<html>")) }, false, 0, 0},
		{"too large", func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"name":"` + strings.Repeat("a", place.MaxReverseGeocodeBody) + `"}`))
		}, false, 0, 0},
	} {
		n, g, dl, _ := provider(t, c.h)
		_, err := n.Reverse(dl, g, 1, 2)
		if err == nil {
			t.Errorf("%s: no error", c.name)
			continue
		}
		pe := asProviderError(t, err)
		if pe.Retryable != c.retryable || pe.RetryAfter != c.after || pe.StatusCode != c.status {
			t.Errorf("%s: %+v", c.name, pe)
		}
	}
	// A refused connection is retryable; a disabled aggregate is no call.
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	n := ops.NewNominatim(clk)
	g := place.Geocoding{Provider: "nominatim", NominatimEndpoint: url, Language: "en", UserAgent: "a"}
	if _, err := n.Reverse(wait.DeliveryProjection.Start(clk), g, 1, 2); !asProviderError(t, err).Retryable {
		t.Errorf("connection refused: %v", err)
	}
	if _, err := n.Reverse(wait.DeliveryProjection.Start(clk), place.DefaultGeocoding(), 1, 2); asProviderError(t, err).Retryable {
		t.Error("a disabled aggregate is retried")
	}
	g.NominatimEndpoint = "http://[::1"
	if _, err := n.Reverse(wait.DeliveryProjection.Start(clk), g, 1, 2); asProviderError(t, err).Retryable {
		t.Error("a bad endpoint is retried")
	}
}
