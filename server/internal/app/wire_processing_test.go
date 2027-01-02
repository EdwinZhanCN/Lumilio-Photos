package app

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	pipelineops "lumilio.dev/server/internal/pipeline/ops"
	"lumilio.dev/server/internal/processing"
	"lumilio.dev/server/internal/work"
	"lumilio.dev/server/internal/work/states"
)

func TestProcessingIsWiredAtItsBatchAndRegistersNoSchema(t *testing.T) {
	found := false
	for _, w := range sortedWirings() {
		if w.Unit == "processing" {
			found = w.Batch == 21
		}
	}
	if !found {
		t.Error("processing is not wired at batch 21")
	}
	for _, e := range schemaTable {
		if e.name == "processing" {
			t.Error("processing has no table, so no schema")
		}
	}
}

func TestProcessingWiringRegistersTheRoutes(t *testing.T) {
	g := &Gen{}
	if err := Provide(g, pipelineops.New(pipelineops.Config{Clock: clock.NewFake(time.Time{})})); err != nil {
		t.Fatal(err)
	}
	if err := wireProcessing(g); err != nil {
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
	want := []string{
		"GET /api/v1/admin/processing", "GET /api/v1/admin/processing/diagnostics",
		"GET /api/v1/admin/processing/stages/{stage}/items", "GET /api/v1/processing", "POST /api/v1/admin/processing/stages/{stage}/retry",
	}
	if !slices.Equal(got, want) {
		t.Errorf("routes = %v, want %v", got, want)
	}
	if len(g.loops) != 0 || len(g.steps) != 0 || len(g.sources) != 0 {
		t.Errorf("the unit adds no loop, step or source: %v %v %v", g.loops, g.steps, g.sources)
	}
}

// The routes run over the generation's catalog and every registered schema:
// the statements of the cards, of every stage's two lists and of every retry
// are valid against the whole catalog, an empty library is all idle, and the
// diagnostics are the generation's ledger.
func TestProcessingWiringServesTheRoutesOverTheGenerationCatalog(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	cat, err := catalog.Open(wait.WriteBackground.Start(clk), catalog.Config{
		Path: filepath.Join(t.TempDir(), "state", "catalog.sqlite3"), Schemas: orderedSchemas(), Clock: clk, IDs: &id.Sequence{},
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = cat.Close(wait.Shutdown.Start(clk)) })
	reg := func(name string) int64 {
		got, err := catalog.Transact(cat.Writer, wait.WriteForeground.Start(clk), authstore.Users{}.Register(authstore.Registration{
			Username: name, PasswordHash: "h", UserHandle: []byte("handle-" + name),
		}))
		if err != nil {
			t.Fatalf("register %s: %v", name, err)
		}
		return int64(got.User.ID)
	}
	adminID, aliceID := reg("admin"), reg("alice")
	ledger := work.NewLedger(clk)
	ledger.Insert(ledger.Mark(), []states.Insert{{Kind: "backup_catalog", Key: "k", Priority: states.Maintenance}})

	g := &Gen{Clock: clk, Catalog: cat, Foreground: cat.Writer, Background: cat.Writer.Background(), Ledger: ledger}
	if err := Provide(g, pipelineops.New(pipelineops.Config{Clock: clk})); err != nil {
		t.Fatal(err)
	}
	if err := wireProcessing(g); err != nil {
		t.Fatal(err)
	}
	tokens := map[string]httpapi.Principal{"a": {User: ownerID(adminID), Admin: true}, "u": {User: ownerID(aliceID)}}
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
		Reader: cat.Reader, Clock: clk, IDs: &id.Sequence{},
	})
	if err != nil {
		t.Fatalf("bind: %v", err)
	}

	rec := serveAs(h, "GET", "/api/v1/admin/processing", "a", "")
	if rec.Code != 200 {
		t.Fatalf("summary: %d %s", rec.Code, rec.Body)
	}
	var sum struct {
		Overview struct {
			MediaTotal int64 `json:"media_total"`
		} `json:"overview"`
		Stages []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Done   *int64 `json:"done"`
		} `json:"stages"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &sum); err != nil {
		t.Fatal(err)
	}
	if len(sum.Stages) != len(processing.Stages) {
		t.Fatalf("stages = %+v", sum.Stages)
	}
	for i, st := range sum.Stages {
		// The ledger's one delivery is a backup not yet taken, which is no running work.
		if st.ID != string(processing.Stages[i].ID) || st.Status != "idle" || (st.Done != nil) != (processing.Stages[i].AssetStage != "") {
			t.Errorf("stage %d = %+v", i, st)
		}
	}
	rec = serveAs(h, "GET", "/api/v1/admin/processing/diagnostics", "a", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"available":1`) || !strings.Contains(rec.Body.String(), `"name":"catalog_macro"`) {
		t.Errorf("diagnostics: %d %s", rec.Code, rec.Body)
	}
	for _, spec := range processing.Stages {
		for _, st := range []string{"failed", "queued"} {
			rec := serveAs(h, "GET", "/api/v1/admin/processing/stages/"+string(spec.ID)+"/items?state="+st, "a", "")
			if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"items":[]}` {
				t.Errorf("%s %s: %d %s", spec.ID, st, rec.Code, rec.Body)
			}
		}
		rec := serveAs(h, "POST", "/api/v1/admin/processing/stages/"+string(spec.ID)+"/retry", "a", "")
		if spec.Retryable && (rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"accepted":0,"remaining":0}`) {
			t.Errorf("retry %s: %d %s", spec.ID, rec.Code, rec.Body)
		}
		if !spec.Retryable && rec.Code != 409 {
			t.Errorf("retry %s: %d %s", spec.ID, rec.Code, rec.Body)
		}
	}
	for _, path := range []string{"/admin/processing", "/admin/processing/diagnostics", "/admin/processing/stages/metadata/items?state=failed"} {
		if rec := serveAs(h, "GET", "/api/v1"+path, "u", ""); rec.Code != 403 {
			t.Errorf("%s as a user: %d", path, rec.Code)
		}
		if rec := serveAs(h, "GET", "/api/v1"+path, "", ""); rec.Code != 401 {
			t.Errorf("%s anonymous: %d", path, rec.Code)
		}
	}
}

func ownerID(v int64) owner.UserID { return owner.UserID(v) }
