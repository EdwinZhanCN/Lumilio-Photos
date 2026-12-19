package ops

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/species"
)

// provider answers one request at a time (the service never overlaps its
// requests), so the list of what it saw is replaced whole.
type provider struct {
	seen atomic.Pointer[[]string]
	h    func(w http.ResponseWriter, r *http.Request)
}

func (p *provider) requests() []string {
	if v := p.seen.Load(); v != nil {
		return *v
	}
	return nil
}

func (p *provider) serve(t *testing.T) *Service {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next := append(append([]string(nil), p.requests()...), r.URL.RequestURI())
		p.seen.Store(&next)
		p.h(w, r)
	}))
	t.Cleanup(srv.Close)
	return New(srv.URL+"/", srv.Client())
}

func deadline() wait.Deadline {
	return wait.SpeciesLookup.Start(clock.NewFake(time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)))
}

const searchHit = `{"results":[{"id":75046}]}`
const record = `{"results":[{"id":75046,"name":"Rucervus duvaucelii","preferred_common_name":"Barasingha",
 "wikipedia_summary":"<p>A deer &amp; more</p>","wikipedia_url":"https://en.wikipedia.org/wiki/Rucervus_duvaucelii",
 "default_photo":{"id":231650420,"large_url":"https://img/large.jpeg","attribution":"(c) R","license_code":"cc-by"}}]}`

func TestFetchFindsTheReference(t *testing.T) {
	p := &provider{h: func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != userAgent || r.Header.Get("Accept") != "application/json" {
			t.Errorf("headers: %v", r.Header)
		}
		if strings.HasPrefix(r.URL.Path, "/taxa/75046") {
			_, _ = w.Write([]byte(record))
			return
		}
		_, _ = w.Write([]byte(searchHit))
	}}
	svc := p.serve(t)
	got, err := svc.Fetch(deadline(), species.Query{ScientificName: " Rucervus duvaucelii ", Locale: "zh_CN"})
	if err != nil {
		t.Fatal(err)
	}
	if got.TaxonID != 75046 || got.WikipediaSummary != "A deer & more" || got.ImageSourceURL != "https://www.inaturalist.org/photos/231650420" || got.Query != "Rucervus duvaucelii" {
		t.Errorf("reference = %+v", got)
	}
	want := []string{"/taxa?locale=zh-CN&per_page=1&q=Rucervus+duvaucelii&rank=species", "/taxa/75046?locale=zh-CN"}
	if strings.Join(p.requests(), " ") != strings.Join(want, " ") {
		t.Errorf("requests = %q, want %q", p.requests(), want)
	}
}

func TestFetchNoQuery(t *testing.T) {
	svc := New("http://127.0.0.1:1", nil)
	if _, err := svc.Fetch(deadline(), species.Query{ScientificName: " ", Locale: "zh"}); !errors.Is(err, species.ErrNoQuery) {
		t.Errorf("err = %v", err)
	}
}

func TestFetchFallsBackToTheCommonName(t *testing.T) {
	p := &provider{h: func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/taxa" && r.URL.Query().Get("q") == "Barasingha":
			_, _ = w.Write([]byte(searchHit))
		case r.URL.Path == "/taxa":
			_, _ = w.Write([]byte(`{"results":[]}`))
		default:
			_, _ = w.Write([]byte(record))
		}
	}}
	got, err := p.serve(t).Fetch(deadline(), species.Query{ScientificName: "Nothing here", CommonName: "Barasingha"})
	if err != nil || got.Query != "Barasingha" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if len(p.requests()) != 3 || strings.Contains(p.requests()[0], "locale") {
		t.Errorf("requests = %q", p.requests())
	}
}

func TestFetchNotFoundCells(t *testing.T) {
	cases := map[string]func(w http.ResponseWriter, r *http.Request){
		"no results": func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"results":[]}`)) },
		"id 0":       func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"results":[{"id":0}]}`)) },
		"404":        func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) },
		"record is empty": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/taxa" {
				_, _ = w.Write([]byte(searchHit))
				return
			}
			_, _ = w.Write([]byte(`{"results":[]}`))
		},
	}
	for name, h := range cases {
		p := &provider{h: h}
		if _, err := p.serve(t).Fetch(deadline(), species.Query{CommonName: "x"}); !errors.Is(err, species.ErrNotFound) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestFetchOtherFailuresEndTheLookup(t *testing.T) {
	cases := map[string]func(w http.ResponseWriter, r *http.Request){
		"status 500": func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusInternalServerError) },
		"status 429": func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTooManyRequests) },
		"bad json":   func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{`)) },
	}
	for name, h := range cases {
		p := &provider{h: h}
		_, err := p.serve(t).Fetch(deadline(), species.Query{ScientificName: "a", CommonName: "b"})
		if err == nil || errors.Is(err, species.ErrNotFound) {
			t.Errorf("%s: err = %v", name, err)
		}
		if len(p.requests()) != 1 {
			t.Errorf("%s: %d requests, want the lookup to stop after the first", name, len(p.requests()))
		}
	}
}

func TestCleanHTML(t *testing.T) {
	cases := map[string]string{
		"":                                   "",
		"<p>The <b>barasingha</b>, also</p>": "The barasingha, also",
		"a &amp; b &lt;i&gt;":                "a & b <i>",
		"  one\n\ttwo   three ":              "one two three",
		"<a href=\"x\">link</a>&nbsp;end":    "link end",
	}
	for in, want := range cases {
		if got := cleanHTML(in); got != want {
			t.Errorf("cleanHTML(%q) = %q, want %q", in, got, want)
		}
	}
}

// rtFunc is a client transport that sees every GET before the provider does.
type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Every GET carries a context deadline of SpeciesRequest from the moment that
// GET began, and never one later than the lookup's own (amendment 458).
func TestEachGetIsBoundedByItsOwnBudget(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC))
	lookup := wait.SpeciesLookup.Start(clk)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/taxa" && r.URL.Query().Get("q") == "Barasingha":
			_, _ = w.Write([]byte(searchHit))
		case r.URL.Path == "/taxa":
			_, _ = w.Write([]byte(`{"results":[]}`))
		default:
			_, _ = w.Write([]byte(record))
		}
	}))
	t.Cleanup(srv.Close)
	type seen struct{ began, due time.Time }
	var gets []seen
	client := &http.Client{Transport: rtFunc(func(r *http.Request) (*http.Response, error) {
		due, ok := r.Context().Deadline()
		if !ok {
			t.Errorf("GET %s has no deadline", r.URL.RequestURI())
		}
		gets = append(gets, seen{began: clk.Now(), due: due})
		clk.Advance(5 * time.Second) // time passes inside the lookup
		return srv.Client().Transport.RoundTrip(r)
	})}
	if _, err := New(srv.URL, client).Fetch(lookup, species.Query{ScientificName: "Nothing here", CommonName: "Barasingha"}); err != nil {
		t.Fatal(err)
	}
	if len(gets) != 3 {
		t.Fatalf("%d GETs, want 3", len(gets))
	}
	for i, g := range gets {
		if g.due.After(g.began.Add(8 * time.Second)) {
			t.Errorf("GET %d due %v, later than SpeciesRequest after it began (%v)", i, g.due, g.began)
		}
		if !g.due.Equal(g.began.Add(8 * time.Second)) {
			t.Errorf("GET %d due %v, want exactly 8 s after it began (%v)", i, g.due, g.began)
		}
		if g.due.After(lookup.At()) {
			t.Errorf("GET %d due %v, later than the lookup's %v", i, g.due, lookup.At())
		}
	}
}

// A GET begun late in a lookup is cut at the lookup's deadline, not at its own.
func TestAGetNeverOutlivesTheLookup(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC))
	lookup := wait.SpeciesLookup.Start(clk)
	clk.Advance(30 * time.Second)
	var due time.Time
	client := &http.Client{Transport: rtFunc(func(r *http.Request) (*http.Response, error) {
		due, _ = r.Context().Deadline()
		return nil, errors.New("stop")
	})}
	_, _ = New("http://provider.invalid", client).Fetch(lookup, species.Query{CommonName: "x"})
	if !due.Equal(lookup.At()) {
		t.Errorf("GET due %v, want the lookup's %v", due, lookup.At())
	}
}
