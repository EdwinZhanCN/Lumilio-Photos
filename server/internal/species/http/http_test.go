package http

import (
	"encoding/json"
	"errors"
	nethttp "net/http"
	"net/http/httptest"
	"testing"
	"time"

	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/httpapitest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/species"
)

// The operation documents itself as the contract does (DESIGN 9.1,
// amendment 483).
func TestFragmentIsTheContracts(t *testing.T) {
	httpapitest.Fragment(t, func(a *httpapi.API) { Register(a, &fakeAPI{}) })
}

var start = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

type fakeAPI struct {
	ref   species.Reference
	err   error
	got   species.Query
	dl    wait.Deadline
	calls int
}

func (f *fakeAPI) Fetch(dl wait.Deadline, q species.Query) (species.Reference, error) {
	f.calls++
	f.dl = dl
	f.got = q
	return f.ref, f.err
}

func newHandler(t *testing.T, api *fakeAPI) nethttp.Handler {
	t.Helper()
	h, err := httpapi.Bind(httpapi.Config{
		Registrations: []httpapi.Registration{func(a *httpapi.API) { Register(a, api) }},
		Deps: httpapi.GateDeps{
			Ready: func(wait.Deadline) (bool, error) { return true, nil },
			Authenticate: func(wait.Deadline, string) (httpapi.Principal, error) {
				return httpapi.Principal{}, errors.New("bad token")
			},
			AgentEnabled: func(wait.Deadline) (bool, error) { return false, nil },
		},
		Origin: httpapi.OriginPolicy{
			Resolve: func(f httpapi.Facts) (httpapi.Origin, error) {
				return httpapi.Origin{TargetOrigin: "http://" + f.Host, BrowserOrigin: "http://" + f.Host}, nil
			},
			Trusted:     func(httpapi.Facts, *httpapi.Origin) error { return nil },
			Normalize:   func(s string) (string, error) { return s, nil },
			CORSAllowed: func(string) bool { return false },
		},
		Clock: clock.NewFake(start), IDs: &id.Sequence{},
	})
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	return h
}

func get(h nethttp.Handler, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(nethttp.MethodGet, path, nil))
	return rec
}

// The recorded scenario species-reference-refusals: no name, blank names and a
// locale alone are refused before the provider is asked.
func TestNoNameIsRefused(t *testing.T) {
	for _, path := range []string{
		"/api/v1/species/reference",
		"/api/v1/species/reference?common_name=%09&scientific_name=++",
		"/api/v1/species/reference?locale=zh",
	} {
		api := &fakeAPI{}
		rec := get(newHandler(t, api), path)
		var body map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if rec.Code != 400 || rec.Header().Get("Content-Type") != "application/problem+json" || body["type"] != "about:blank" || api.calls != 0 {
			t.Errorf("%s: %d %s (%d lookups)", path, rec.Code, rec.Body.String(), api.calls)
		}
	}
}

func TestReferenceAnswer(t *testing.T) {
	api := &fakeAPI{ref: species.Reference{Provider: "inaturalist", Query: "Barasingha", TaxonID: 75046, ScientificName: "Rucervus duvaucelii", ImageLicense: "cc-by"}}
	rec := get(newHandler(t, api), "/api/v1/species/reference?common_name=+Barasingha+&locale=+zh+")
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if api.got != (species.Query{CommonName: "Barasingha", Locale: "zh"}) {
		t.Errorf("query = %+v", api.got)
	}
	var raw map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &raw)
	if raw["taxon_id"] != float64(75046) || raw["provider"] != "inaturalist" || raw["image_license"] != "cc-by" {
		t.Errorf("body = %v", raw)
	}
	for _, k := range []string{"common_name", "wikipedia_summary", "wikipedia_url", "reference_url", "image_url", "image_attribution", "image_source_url"} {
		if _, ok := raw[k]; ok {
			t.Errorf("blank %s is on the wire", k)
		}
	}
}

func TestFailures(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want int
	}{
		"not found": {species.ErrNotFound, 404},
		"provider":  {errors.New("iNaturalist API returned status 500"), 500},
	} {
		rec := get(newHandler(t, &fakeAPI{err: tc.err}), "/api/v1/species/reference?scientific_name=x")
		if rec.Code != tc.want || rec.Header().Get("Content-Type") != "application/problem+json" {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
}

// The deadline handed to Fetch ends no later than SpeciesLookup from the
// request (amendment 458).
func TestFetchGetsTheLookupBudget(t *testing.T) {
	api := &fakeAPI{ref: species.Reference{Provider: "inaturalist"}}
	if rec := get(newHandler(t, api), "/api/v1/species/reference?scientific_name=x"); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if api.dl.At().After(start.Add(32 * time.Second)) {
		t.Errorf("deadline %v is later than SpeciesLookup from the request", api.dl.At())
	}
}
