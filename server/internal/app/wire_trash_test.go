package app

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog"
	duplicateops "lumilio.dev/server/internal/duplicate/ops"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	scanops "lumilio.dev/server/internal/scan/ops"
	sidecarops "lumilio.dev/server/internal/sidecar/ops"
	storageops "lumilio.dev/server/internal/storage/ops"
	"lumilio.dev/server/internal/work"
)

// trashGen is a generation in which the wirings before trash-svc ran: the
// storage service is provided and, as asked, the duplicate and scan wirings made
// their services.
func trashGen(t *testing.T, duplicate, scan bool) *Gen {
	t.Helper()
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	cat, err := catalog.Open(wait.WriteBackground.Start(clk), catalog.Config{
		Path: filepath.Join(t.TempDir(), "state", "catalog.sqlite3"), Schemas: orderedSchemas(), Clock: clk, IDs: &id.Sequence{},
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = cat.Close(wait.Shutdown.Start(clk)) })
	g := &Gen{
		Clock: clk, IDs: &id.Sequence{}, Catalog: cat, Foreground: cat.Writer, Background: cat.Writer.Background(), Coordinator: access.New(clk),
		FS:         repofs.NewGeneration(repofs.NewFence(), repofs.Env{}),
		Dispatcher: work.NewDispatcher(work.DispatcherConfig{Clock: clk, Ledger: work.NewLedger(clk)}),
	}
	if err := Provide(g, &storageops.Service{}); err != nil {
		t.Fatal(err)
	}
	if err := Provide(g, &sidecarops.Service{}); err != nil {
		t.Fatal(err)
	}
	if duplicate {
		if err := wireDuplicate(g); err != nil {
			t.Fatal(err)
		}
	}
	if scan {
		if err := wireScan(g); err != nil {
			t.Fatal(err)
		}
	}
	g.registrations, g.loops, g.steps = nil, nil, nil
	return g
}

// Amendments 473 and 476: after the trash wiring the duplicate service has its
// Delete and the scan service its adoption, so a further registration of either
// is refused.
func TestTrashWiringFillsTheDuplicateAndScanSeams(t *testing.T) {
	g := trashGen(t, true, true)
	if err := wireTrash(g); err != nil {
		t.Fatal(err)
	}
	dup, err := Provided[*duplicateops.Service](g)
	if err != nil {
		t.Fatal(err)
	}
	if err := dup.RegisterTrash(fakeDuplicateTrash{}); !errors.Is(err, duplicateops.ErrTrash) {
		t.Fatalf("a further RegisterTrash: %v", err)
	}
	sc, err := Provided[*scanops.Service](g)
	if err != nil {
		t.Fatal(err)
	}
	if err := sc.RegisterAdoption(func(wait.Deadline, id.ID) error { return nil }); !errors.Is(err, scanops.ErrAdoption) {
		t.Fatalf("a further RegisterAdoption: %v", err)
	}
}

// The wiring needs both services: without one it fails with the error of
// Provided for the first one missing, so a build without them cannot start,
// and nothing was added before the failure.
func TestTrashWiringFailsWithoutTheServicesItFills(t *testing.T) {
	for _, c := range []struct {
		name            string
		duplicate, scan bool
		missing         func(*Gen) error
	}{
		{"no duplicate", false, true, func(g *Gen) error { _, err := Provided[*duplicateops.Service](g); return err }},
		{"no scan", true, false, func(g *Gen) error { _, err := Provided[*scanops.Service](g); return err }},
		{"neither", false, false, func(g *Gen) error { _, err := Provided[*duplicateops.Service](g); return err }},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := trashGen(t, c.duplicate, c.scan)
			want := c.missing(g)
			if want == nil {
				t.Fatal("the service is provided")
			}
			err := wireTrash(g)
			if err == nil || err.Error() != want.Error() {
				t.Fatalf("the wiring: %v, want %v", err, want)
			}
			if len(g.registrations) != 0 || len(g.loops) != 0 || len(g.steps) != 0 || len(g.quiescers) != 0 {
				t.Fatalf("something was added before the failure: %d registrations, %d loops, %d steps", len(g.registrations), len(g.loops), len(g.steps))
			}
		})
	}
}

// DESIGN 8.2 and 8.3: its one startup entry is slot 5.1, its one loop is the
// hourly maintenance, it adds the trash fence, and its eleven operations.
func TestTrashWiringAddsItsStepLoopFenceAndRoutes(t *testing.T) {
	g := trashGen(t, true, true)
	if err := wireTrash(g); err != nil {
		t.Fatal(err)
	}
	if len(g.steps) != 1 || g.steps[0].n != StepTrash || g.steps[0].name != "trash-recover" {
		t.Errorf("steps = %+v", g.steps)
	}
	if len(g.loops) != 1 || g.loops[0].name != "trash-maintenance" {
		t.Errorf("loops = %+v", g.loops)
	}
	if len(g.quiescers) != 1 || g.quiescers[0].name != "trash" {
		t.Errorf("quiescers = %+v", g.quiescers)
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
	want := []string{
		"DELETE /api/v1/assets/{id}",
		"GET /api/v1/assets/trash-holds",
		"GET /api/v1/assets/{id}/availability",
		"POST /api/v1/assets/accept-retention",
		"POST /api/v1/assets/delete-impact",
		"POST /api/v1/assets/delete-permanently",
		"POST /api/v1/assets/empty-trash",
		"POST /api/v1/assets/remove-missing",
		"POST /api/v1/assets/restore",
		"POST /api/v1/assets/trash",
		"POST /api/v1/assets/{id}/restore",
	}
	if !slices.Equal(got, want) {
		t.Errorf("operations = %v", got)
	}
}

func TestTrashSchemaAndWiringAreAtTheirBatches(t *testing.T) {
	requireSchema(t, "trash", 12, "trash_operations", "trash_retention")
	found := false
	for _, w := range sortedWirings() {
		if w.Unit == "trash-svc" {
			found = w.Batch == 26
		}
	}
	if !found {
		t.Error("trash-svc is not wired at batch 26")
	}
}

// trashHandler binds the routes wireTrash added to g, the tokens naming the
// signed-in callers.
func trashHandler(t *testing.T, g *Gen, tokens map[string]httpapi.Principal) http.Handler {
	t.Helper()
	var regs []httpapi.Registration
	for _, reg := range g.registrations {
		regs = append(regs, reg.register)
	}
	h, err := httpapi.Bind(httpapi.Config{
		Registrations: regs,
		Deps: httpapi.GateDeps{
			Ready: func(wait.Deadline) (bool, error) { return true, nil },
			Authenticate: func(_ wait.Deadline, token string) (httpapi.Principal, error) {
				p, ok := tokens[token]
				if !ok {
					return httpapi.Principal{}, errors.New("bad token")
				}
				return p, nil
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
		Reader: g.Catalog.Reader, Clock: g.Clock, IDs: &id.Sequence{},
	})
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	return h
}

// Amendment 567 (B1 fixed): through the wiring, an anonymous empty-trash and
// trash-holds, with no header or with a token the verifier refuses, answer 401
// auth/authentication-required; a body without confirm is still huma's 400; a
// signed-in caller lists the held Assets.
func TestTrashWiringRefusesAnAnonymousEmptyTrashAndHolds(t *testing.T) {
	g := trashGen(t, true, true)
	if err := wireTrash(g); err != nil {
		t.Fatal(err)
	}
	h := trashHandler(t, g, map[string]httpapi.Principal{"a": {User: owner.UserID(1), Admin: true}, "alice": {User: owner.UserID(2)}})
	serve := func(method, path, token, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	for _, token := range []string{"", "junk"} {
		for _, c := range []struct{ method, path, body string }{
			{"POST", "/api/v1/assets/empty-trash", `{"confirm":true}`},
			{"GET", "/api/v1/assets/trash-holds", ""},
		} {
			rec := serve(c.method, c.path, token, c.body)
			if rec.Code != 401 || !strings.Contains(rec.Body.String(), "https://lumilio.org/problems/auth/authentication-required") {
				t.Errorf("%s %s as %q: %d %s", c.method, c.path, token, rec.Code, rec.Body)
			}
		}
		if rec := serve("POST", "/api/v1/assets/empty-trash", token, `{}`); rec.Code != 400 {
			t.Errorf("empty-trash without confirm as %q: %d %s", token, rec.Code, rec.Body)
		}
	}
	for _, token := range []string{"alice", "a"} {
		if rec := serve("GET", "/api/v1/assets/trash-holds", token, ""); rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"asset_ids":[],"count":0,"retention_days":0}` {
			t.Errorf("trash-holds as %q: %d %s", token, rec.Code, rec.Body)
		}
	}
}
