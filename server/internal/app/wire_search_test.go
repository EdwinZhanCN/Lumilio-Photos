package app

import (
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/search/ops"
	settingsops "lumilio.dev/server/internal/settings/ops"
)

func searchGen(t *testing.T) *Gen {
	t.Helper()
	g := trashGen(t, false, false)
	if err := Provide[*settingsops.Service](g, &settingsops.Service{}); err != nil {
		t.Fatal(err)
	}
	if err := wireLumen(g); err != nil {
		t.Fatal(err)
	}
	if err := wireBrowse(g); err != nil {
		t.Fatal(err)
	}
	g.registrations, g.loops, g.steps, g.sources, g.repairs, g.closers = nil, nil, nil, nil, nil, nil
	return g
}

// The search wiring needs what the earlier wirings provide.
func TestSearchWiringNeedsItsProviders(t *testing.T) {
	if err := wireSearch(trashGen(t, false, false)); err == nil {
		t.Error("wireSearch with no settings, inference client or gallery succeeded")
	}
}

// The search wiring adds its five operations, its two sources and its
// repair, the OCR index's step 7.2 entry and its closer, and the vector-index
// loop; the gallery's semantic list is registered once.
func TestSearchWiringAddsItsParts(t *testing.T) {
	g := searchGen(t)
	if err := wireSearch(g); err != nil {
		t.Fatal(err)
	}
	if len(g.loops) != 1 || g.loops[0].name != "vector-index" {
		t.Errorf("loops = %+v", g.loops)
	}
	if len(g.steps) != 1 || g.steps[0].n != StepStores || g.steps[0].name != "search-stores" {
		t.Errorf("steps = %+v", g.steps)
	}
	if len(g.closers) != 1 || g.closers[0].name != "ocr-index" {
		t.Errorf("closers = %+v", g.closers)
	}
	var sources []string
	for _, s := range g.sources {
		sources = append(sources, s.Name)
	}
	if !slices.Equal(sources, []string{"ocr-projection", "asset-reindex"}) {
		t.Errorf("sources = %v", sources)
	}
	if len(g.repairs) != 1 || g.repairs[0].Name != "ocr-projection-open" {
		t.Errorf("repairs = %+v", g.repairs)
	}
	// agent-svc reaches the search seams through the provided service
	// (amendment 551).
	if svc, err := Provided[*ops.Service](g); err != nil || svc == nil {
		t.Errorf("search service not provided: %v", err)
	}
	if len(g.registrations) != 1 {
		t.Fatalf("%d registrations", len(g.registrations))
	}
	api := httpapi.NewSpecAPI()
	g.registrations[0].register(api)
	if err := api.Err(); err != nil {
		t.Fatal(err)
	}
	got := api.Operations()
	slices.Sort(got)
	want := []string{
		"GET /api/v1/assets/indexing/rebuild/{receipt_id}",
		"GET /api/v1/assets/indexing/stats",
		"POST /api/v1/assets/indexing/rebuild",
		"POST /api/v1/assets/search",
		"POST /api/v1/assets/search/by-image",
	}
	if !slices.Equal(got, want) {
		t.Errorf("operations = %v", got)
	}
	// A second wiring in one generation is refused: the deliveries and the
	// gallery's semantic list take one registration each.
	if err := wireSearch(g); err == nil {
		t.Error("search wired twice in one generation")
	}
}

func TestSearchWiringIsAtItsBatch(t *testing.T) {
	found := false
	for _, w := range sortedWirings() {
		if w.Unit == "search-svc" {
			found = w.Batch == 27
		}
	}
	if !found {
		t.Error("search-svc is not wired at batch 27")
	}
}

// Amendment 567 (B2 fixed): through the wiring, an anonymous text search, a
// similar search and an image search, with no header or with a token the
// verifier refuses, answer 401 auth/authentication-required; a signed-in
// caller's search of the empty library answers 200.
func TestSearchWiringRefusesAnAnonymousSearch(t *testing.T) {
	g := searchGen(t)
	if err := wireSearch(g); err != nil {
		t.Fatal(err)
	}
	h := trashHandler(t, g, map[string]httpapi.Principal{"a": {User: owner.UserID(1), Admin: true}, "alice": {User: owner.UserID(2)}})
	serve := func(path, token, contentType, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set("Content-Type", contentType)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	var form strings.Builder
	mw := multipart.NewWriter(&form)
	part, err := mw.CreateFormFile("file", "q.jpg")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte("an image"))
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{"", "junk"} {
		for _, c := range []struct{ path, contentType, body string }{
			{"/api/v1/assets/search", "application/json", `{"query":"cat"}`},
			{"/api/v1/assets/search", "application/json", `{"similar_to_asset_id":"` + id.Nth(9).String() + `"}`},
			{"/api/v1/assets/search/by-image", mw.FormDataContentType(), form.String()},
		} {
			rec := serve(c.path, token, c.contentType, c.body)
			if rec.Code != 401 || !strings.Contains(rec.Body.String(), "https://lumilio.org/problems/auth/authentication-required") {
				t.Errorf("%s %s as %q: %d %s", c.path, c.body, token, rec.Code, rec.Body)
			}
		}
	}
	for _, token := range []string{"alice", "a"} {
		if rec := serve("/api/v1/assets/search", token, "application/json", `{"query":"cat"}`); rec.Code != 200 {
			t.Errorf("search as %q: %d %s", token, rec.Code, rec.Body)
		}
	}
}
