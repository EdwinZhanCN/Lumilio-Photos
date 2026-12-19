package app

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	storageops "lumilio.dev/server/internal/storage/ops"
	"lumilio.dev/server/internal/upload/ops"
	"lumilio.dev/server/internal/work"
	"lumilio.dev/server/internal/work/states"
)

// upload-core registers the schema at batch 12; upload-svc is wired at batch 22.
func TestUploadIsWiredAtItsBatch(t *testing.T) {
	requireSchema(t, "upload", 12, "repository_staging_commits")
	found := false
	for _, w := range sortedWirings() {
		if w.Unit == "upload-svc" {
			found = w.Batch == 22
		}
	}
	if !found {
		t.Error("upload-svc is not wired at batch 22")
	}
}

// The ingest delivery is one of the closed routes.
func TestUploadDeliveryIsAKnownRoute(t *testing.T) {
	reg := ops.New(ops.Config{}).IngestRegistration()
	if !states.KnownRoute(reg.Kind, reg.Group) || reg.Kind != "ingest_asset" {
		t.Errorf("route (%s, %s)", reg.Kind, reg.Group)
	}
}

// The wiring registers the eight operations, the delivery, its source and the two
// loops of the unit, and no startup step.
func TestUploadWiringRegistersTheUnit(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	ledger := work.NewLedger(clk)
	g := &Gen{
		Clock: clk, Catalog: &catalog.Catalog{}, Coordinator: access.New(clk),
		FS:         repofs.NewGeneration(repofs.NewFence(), repofs.Env{}),
		Dispatcher: work.NewDispatcher(work.DispatcherConfig{Clock: clk, Ledger: ledger}),
	}
	if err := Provide(g, &storageops.Service{}); err != nil {
		t.Fatal(err)
	}
	if err := wireUpload(g); err != nil {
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
		"GET /api/v1/assets/batch/config", "GET /api/v1/assets/batch/operations", "GET /api/v1/assets/batch/operations/stream",
		"GET /api/v1/assets/batch/progress", "POST /api/v1/assets", "POST /api/v1/assets/batch", "POST /api/v1/assets/batch/sessions",
		"POST /api/v1/assets/precheck",
	}
	if !slices.Equal(got, want) {
		t.Errorf("operations = %v, want %v", got, want)
	}
	var loops []string
	for _, l := range g.loops {
		loops = append(loops, l.name)
	}
	slices.Sort(loops)
	if !slices.Equal(loops, []string{"upload-manifest-writer", "upload-staging-sweep"}) {
		t.Errorf("loops = %v", loops)
	}
	if len(g.sources) != 1 || g.sources[0].Name != "ingest-receipts" {
		t.Errorf("sources = %v", g.sources)
	}
	if len(g.steps) != 0 {
		t.Errorf("upload-svc registers no startup step: %v", g.steps)
	}
	// Without the storage service nothing is wired: the generation does not start.
	if err := wireUpload(&Gen{}); err == nil {
		t.Error("wired without the storage service")
	}
}

// The configuration the wiring hands the operations is the generation's: the
// Stamper of its own Coordinator, without which every handle carries the zero
// Cutover and is refused busy once the Repository has a committed barrier, and
// another Coordinator's sequence would be refused or admitted regardless of
// this generation's commits (DESIGN 11, amendment 530).
func TestUploadWiringPassesTheGenerationsValuesThrough(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	coord := access.New(clk)
	g := &Gen{
		Clock: clk, Catalog: &catalog.Catalog{Reader: &catalog.Reader{}}, Coordinator: coord,
		FS:    repofs.NewGeneration(repofs.NewFence(), repofs.Env{}),
		Reads: repofs.NewReads(repofs.Env{}), ScanFS: repofs.NewScanFS(repofs.Env{}),
	}
	sessions := ops.NewSessions()
	cfg := uploadConfig(g, &storageops.Service{}, sessions)
	if cfg.Stamper == (access.Stamper{}) || cfg.Stamper != coord.Stamper() || cfg.Stamper == access.New(clk).Stamper() {
		t.Error("the stamper is not the generation's coordinator's")
	}
	if cfg.Reader != g.Catalog.Reader || cfg.Catalog == nil || cfg.Admit == nil {
		t.Errorf("reader %p, catalog %v, admit set %v", cfg.Reader, cfg.Catalog, cfg.Admit != nil)
	}
	if cfg.Upload != g.FS.Upload || cfg.Scan != g.ScanFS || cfg.Reads != g.Reads || cfg.Sidecars != ops.SidecarReader(g.FS.Sidecars) {
		t.Error("a file capability is not the generation's")
	}
	if cfg.Clock != g.Clock || cfg.Sessions != sessions {
		t.Error("the clock or the sessions are not the generation's")
	}
}

// Amendment 571 (B-566b, B-571a, B-571b fixed): through the wiring, the five
// upload routes with no header or with a token the verifier refuses answer
// 401 auth/authentication-required before anything is read; the session and
// the precheck with {} are still huma's 400 for nobody.
func TestUploadWiringRefusesAnonymousUploads(t *testing.T) {
	g := trashGen(t, false, false)
	if err := wireUpload(g); err != nil {
		t.Fatal(err)
	}
	h := trashHandler(t, g, map[string]httpapi.Principal{"alice": {User: owner.UserID(2)}})
	var form bytes.Buffer
	w := multipart.NewWriter(&form)
	fw, _ := w.CreateFormFile("file", "anon.jpg")
	_, _ = fw.Write([]byte("x"))
	_ = w.Close()
	serve := func(method, path, token, contentType string, body []byte) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	for _, token := range []string{"", "junk"} {
		for _, c := range []struct {
			method, path, contentType string
			body                      []byte
		}{
			{http.MethodPost, "/api/v1/assets", w.FormDataContentType(), form.Bytes()},
			{http.MethodPost, "/api/v1/assets/batch", w.FormDataContentType(), form.Bytes()},
			{http.MethodPost, "/api/v1/assets/batch/sessions", "application/json", []byte(`{"filename":"a.jpg","total_chunks":1,"total_size":10}`)},
			{http.MethodGet, "/api/v1/assets/batch/progress", "", nil},
			{http.MethodPost, "/api/v1/assets/precheck", "application/json", []byte(`{"files":[{"hash":"h","size":1}]}`)},
		} {
			rec := serve(c.method, c.path, token, c.contentType, c.body)
			if rec.Code != 401 || !strings.Contains(rec.Body.String(), "https://lumilio.org/problems/auth/authentication-required") {
				t.Errorf("%s %s as %q: %d %s", c.method, c.path, token, rec.Code, rec.Body)
			}
		}
		for _, path := range []string{"/api/v1/assets/batch/sessions", "/api/v1/assets/precheck"} {
			if rec := serve(http.MethodPost, path, token, "application/json", []byte(`{}`)); rec.Code != 400 {
				t.Errorf("%s {} as %q: %d %s", path, token, rec.Code, rec.Body)
			}
		}
	}
}
