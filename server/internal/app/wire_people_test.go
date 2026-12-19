package app

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	authops "lumilio.dev/server/internal/auth/ops"
	browseops "lumilio.dev/server/internal/browse/ops"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/owner"
	peopleops "lumilio.dev/server/internal/people/ops"
	pipelineops "lumilio.dev/server/internal/pipeline/ops"
	"lumilio.dev/server/internal/repofs/access"
)

func peopleGen(t *testing.T, auth, browse bool) *Gen {
	t.Helper()
	return peopleGenWith(t, auth, browse, true)
}

// peopleGenWith is a generation whose earlier wirings provided the auth,
// gallery and pipeline services as asked.
func peopleGenWith(t *testing.T, auth, browse, pipeline bool) *Gen {
	t.Helper()
	clk := clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	g := &Gen{Catalog: &catalog.Catalog{}, Clock: clk, Coordinator: access.New(clk)}
	if pipeline {
		if err := Provide(g, pipelineops.New(pipelineops.Config{Clock: clk})); err != nil {
			t.Fatal(err)
		}
	}
	if auth {
		if err := Provide(g, &authops.Service{}); err != nil {
			t.Fatal(err)
		}
	}
	if browse {
		if err := Provide(g, &browseops.Service{}); err != nil {
			t.Fatal(err)
		}
	}
	return g
}

func TestPeopleSvcWiredAtItsBatch(t *testing.T) {
	found := false
	for _, w := range sortedWirings() {
		if w.Unit == "people-svc" {
			found = w.Batch == 29
		}
	}
	if !found {
		t.Error("people-svc is not wired at batch 29")
	}
}

// The crops need the auth service (the media token, DESIGN 9.5), a person's
// Assets the gallery's service, and the rebuild's ends the pipeline's service
// (DESIGN 8.2, amendment 564), all of earlier wirings: without one the wiring
// fails with the Provided error.
func TestPeopleWiringNeedsAuthBrowseAndPipeline(t *testing.T) {
	if err := wirePeople(peopleGen(t, false, true)); err == nil {
		t.Error("people was wired with no auth service")
	}
	if err := wirePeople(peopleGen(t, true, false)); err == nil {
		t.Error("people was wired with no browse service")
	}
	g := peopleGenWith(t, true, true, false)
	_, want := Provided[*pipelineops.Service](g)
	if err := wirePeople(g); err == nil || want == nil || err.Error() != want.Error() {
		t.Errorf("people wired with no pipeline service: %v, want the Provided error %v", err, want)
	}
}

// After the pipeline and people wirings the rebuild's ends are registered on
// the provided pipeline service: a further RegisterRebuildEnds is refused
// (amendment 564).
func TestPeopleWiringRegistersTheRebuildEnds(t *testing.T) {
	g := peopleGen(t, true, true)
	if err := wirePeople(g); err != nil {
		t.Fatal(err)
	}
	pipeline, err := Provided[*pipelineops.Service](g)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := Provided[*peopleops.Service](g)
	if err != nil {
		t.Fatal(err)
	}
	if err := pipeline.RegisterRebuildEnds(svc); !errors.Is(err, pipelineops.ErrRebuildEnds) {
		t.Fatalf("a further RegisterRebuildEnds: %v, want ErrRebuildEnds", err)
	}
}

// The wiring provides the service, registers the thirteen operations through
// huma (the person's events and relations are event-svc's), and adds one step: the fence a dead process left goes at slot 6
// (DESIGN 6.6, 8.2). It adds no loop and no source.
func TestPeopleWiringRegistersTheOperationsAndTheFenceStep(t *testing.T) {
	g := peopleGen(t, true, true)
	if err := wirePeople(g); err != nil {
		t.Fatal(err)
	}
	if _, err := Provided[*peopleops.Service](g); err != nil {
		t.Fatal(err)
	}
	api := httpapi.NewSpecAPI()
	for _, r := range g.registrations {
		r.register(api)
	}
	if err := api.Err(); err != nil {
		t.Fatal(err)
	}
	got := api.Operations()
	slices.Sort(got)
	const base = "/api/v1/people"
	want := []string{
		"GET " + base, "GET " + base + "/{id}", "GET " + base + "/{id}/cover", "GET " + base + "/{id}/faces",
		"GET " + base + "/{id}/faces/{faceId}/crop", "PATCH " + base + "/{id}", "POST " + base + "/rebuild",
		"POST " + base + "/{id}/assets/list", "POST " + base + "/{id}/faces/{faceId}/move",
		"POST " + base + "/{id}/faces/{faceId}/remove", "POST " + base + "/{id}/merge",
		"PUT " + base + "/{id}/cover", "PUT " + base + "/{id}/hidden",
	}
	if !slices.Equal(got, want) {
		t.Errorf("operations = %v\nwant %v", got, want)
	}
	if len(g.steps) != 1 || g.steps[0].n != StepSettle || g.steps[0].name != "people-rebuild-fence" {
		t.Errorf("steps = %v, want people-rebuild-fence at StepSettle", g.steps)
	}
	if len(g.loops) != 0 || len(g.sources) != 0 {
		t.Errorf("the unit adds no loop or source: %v %v", g.loops, g.sources)
	}
}

// Amendment 567 (B2 fixed): through the wiring, the four people reads with
// no header or with a token the verifier refuses answer 401
// auth/authentication-required, an unknown person id included, before
// anything is read.
func TestPeopleWiringRefusesAnonymousReads(t *testing.T) {
	g := peopleGen(t, true, true)
	if err := wirePeople(g); err != nil {
		t.Fatal(err)
	}
	h := trashHandler(t, g, map[string]httpapi.Principal{"alice": {User: owner.UserID(2)}})
	for _, token := range []string{"", "junk"} {
		for _, c := range []struct{ method, path, body string }{
			{http.MethodGet, "/api/v1/people", ""},
			{http.MethodGet, "/api/v1/people/987654", ""},
			{http.MethodGet, "/api/v1/people/987654/faces", ""},
			{http.MethodPost, "/api/v1/people/987654/assets/list", "{}"},
		} {
			req := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
			if c.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			if token != "" {
				req.Header.Set("Authorization", "Bearer "+token)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != 401 || !strings.Contains(rec.Body.String(), "https://lumilio.org/problems/auth/authentication-required") {
				t.Errorf("%s %s as %q: %d %s", c.method, c.path, token, rec.Code, rec.Body)
			}
		}
	}
}
