package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/owner"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/storage"
	storageops "lumilio.dev/server/internal/storage/ops"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// Amendment 454 section 2: an `adopt_primary_repository` row is recovered by
// storage's own step 4, through the recoverer wireSetup registers for that
// kind. The generation is the real wiring over a real catalog; the row is one
// an adoption left behind (its tree and marker are on disk, no repository row
// is registered), and the storage service's start-up recovery settles it. A
// wiring that registered no recoverer, or one under another kind, leaves the
// row running.
func TestSetupRegistersTheAdoptRecovererWithStorage(t *testing.T) {
	clk := clock.System()
	dir := t.TempDir()
	cat, err := catalog.Open(wait.WriteBackground.Start(clk), catalog.Config{
		Path: filepath.Join(dir, "state", "catalog.sqlite3"), Schemas: orderedSchemas(), Clock: clk, IDs: &id.Sequence{},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := cat.Close(wait.Shutdown.Start(clk)); err != nil {
			t.Errorf("close: %v", err)
		}
	})
	g := &Gen{
		Clock: clk, IDs: &id.Sequence{}, Group: run.NewGroup(clk),
		Catalog: cat, Foreground: cat.Writer, Background: cat.Writer.Background(),
		Coordinator: access.New(clk),
	}
	if err := g.Coordinator.StartOwnership(); err != nil {
		t.Fatal(err)
	}
	g.FS = repofs.NewGeneration(repofs.NewFence(), repofs.Env{Admit: g.Coordinator, IDs: g.IDs})
	st := storageops.New(storageops.Config{
		Catalog: storageops.NewCatalog(cat.Reader, g.Foreground, g.Background), Clock: clk, IDs: g.IDs,
		Coordinator: g.Coordinator, Lifecycle: g.FS.Lifecycle, Host: "test-host",
	})
	if err := Provide(g, st); err != nil {
		t.Fatal(err)
	}
	if err := wireSetup(g); err != nil {
		t.Fatal(err)
	}

	// The crashed adoption: a tree with a valid marker, no repository row.
	rid := id.Nth(9001)
	tree := filepath.Join(t.TempDir(), "primary")
	lc := g.FS.Lifecycle
	if _, err := lc.PrepareTarget(tree); err != nil {
		t.Fatal(err)
	}
	if err := lc.Init(tree); err != nil {
		t.Fatal(err)
	}
	m, err := repofs.NewRepoMarker(rid, "Leftover", clk.Now(), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := lc.WriteRepoMarkerGuarded(tree, m, id.ID{}); err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]any{"path": tree, "storage_location_id": id.Nth(1001).String(), "repository_id": rid.String()})
	state, _ := json.Marshal(map[string]any{"repository_id": rid.String()})
	began, err := catalog.Transact(g.Foreground, wait.WriteBackground.Start(clk), storagestore.Operations{}.Begin(storagestore.BeginRequest{
		RequestID: "crash", Kind: storage.KindAdoptPrimaryRepository, Payload: payload, Actor: "web:user:1",
		TargetType: "repository", TargetID: rid.String(), State: state,
	}))
	if err != nil {
		t.Fatal(err)
	}

	if err := st.Recover(wait.Quiesce.Start(clk)); err != nil {
		t.Fatal(err)
	}
	got, err := catalog.View(cat.Reader, wait.ReadSnapshot.Start(clk), storagestore.Operations{}.ByID(began.Row.OperationID))
	if err != nil {
		t.Fatal(err)
	}
	if !got.Found || got.Row.Status != storage.StatusRolledBack {
		t.Fatalf("the adoption row after storage's step 4 = %+v, want rolled_back", got.Row)
	}
}

// Amendment 567 decision 6 (B5), over the real wiring, catalog and disk: a
// plain user who asks for the Primary Repository before setup with a valid body
// is refused 403 auth/permission-denied and nothing is made: the status still
// reads not initialized, no Repository row and no journal row exist, and the
// configured storage path holds nothing new.
func TestAPlainUserBeforeSetupCreatesNoPrimaryRepository(t *testing.T) {
	clk := clock.System()
	dir := t.TempDir()
	cat, err := catalog.Open(wait.WriteBackground.Start(clk), catalog.Config{
		Path: filepath.Join(dir, "state", "catalog.sqlite3"), Schemas: orderedSchemas(), Clock: clk, IDs: &id.Sequence{},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := cat.Close(wait.Shutdown.Start(clk)); err != nil {
			t.Errorf("close: %v", err)
		}
	})
	reg := func(name string) owner.UserID {
		got, err := catalog.Transact(cat.Writer, wait.WriteForeground.Start(clk), authstore.Users{}.Register(authstore.Registration{
			Username: name, PasswordHash: "h", UserHandle: []byte("handle-" + name),
		}))
		if err != nil {
			t.Fatalf("register %s: %v", name, err)
		}
		return got.User.ID
	}
	adminID, aliceID := reg("admin"), reg("alice")
	storagePath := filepath.Join(dir, "storage")
	if err := os.MkdirAll(storagePath, 0o755); err != nil {
		t.Fatal(err)
	}
	g := &Gen{
		Clock: clk, IDs: &id.Sequence{}, Group: run.NewGroup(clk),
		Catalog: cat, Foreground: cat.Writer, Background: cat.Writer.Background(),
		Coordinator: access.New(clk),
	}
	g.Config.Storage.Path = storagePath
	if err := g.Coordinator.StartOwnership(); err != nil {
		t.Fatal(err)
	}
	g.FS = repofs.NewGeneration(repofs.NewFence(), repofs.Env{Admit: g.Coordinator, IDs: g.IDs})
	st := storageops.New(storageops.Config{
		Catalog: storageops.NewCatalog(cat.Reader, g.Foreground, g.Background), Clock: clk, IDs: g.IDs,
		Coordinator: g.Coordinator, Lifecycle: g.FS.Lifecycle, Host: "test-host", DefaultPath: storagePath,
		TokenKey: make([]byte, 32),
	})
	if err := Provide(g, st); err != nil {
		t.Fatal(err)
	}
	if err := wireSetup(g); err != nil {
		t.Fatal(err)
	}
	// Storage's step 4 registers the Default Storage Location (no Repository).
	if err := st.Recover(wait.Quiesce.Start(clk)); err != nil {
		t.Fatal(err)
	}
	tokens := map[string]httpapi.Principal{"admin": {User: adminID, Admin: true}, "alice": {User: aliceID}}
	var regs []httpapi.Registration
	for _, r := range g.registrations {
		regs = append(regs, r.register)
	}
	h, err := httpapi.Bind(httpapi.Config{
		Registrations: regs,
		Deps: httpapi.GateDeps{
			Ready: g.gate.Ready,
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
	entries := func() []string {
		des, err := os.ReadDir(storagePath)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, e := range des {
			names = append(names, e.Name())
		}
		return names
	}
	before := entries()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/setup/primary-repository", strings.NewReader(`{"name":"Primary"}`))
	req.Header.Set("Authorization", "Bearer alice")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "alice-1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 403 || !strings.Contains(rec.Body.String(), `"type":"https://lumilio.org/problems/auth/permission-denied"`) {
		t.Fatalf("a user before setup: %d %s", rec.Code, rec.Body)
	}

	rec = serveAs(h, "GET", "/api/v1/setup/status", "", "")
	var status map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil || rec.Code != 200 {
		t.Fatalf("status: %d %s %v", rec.Code, rec.Body, err)
	}
	if status["initialized"] != false || status["primary_repository_initialized"] != false || status["runtime_state"] != "initializing" {
		t.Fatalf("status after the refusal = %v", status)
	}
	if ready, err := g.gate.Ready(wait.ReadSnapshot.Start(clk)); err != nil || ready {
		t.Fatalf("ready after the refusal = %v, %v", ready, err)
	}
	primary, err := catalog.View(cat.Reader, wait.ReadSnapshot.Start(clk), storagestore.Repositories{}.Primary())
	if err != nil || primary.Found {
		t.Fatalf("a Repository after the refusal: %+v, %v", primary, err)
	}
	journal, err := catalog.View(cat.Reader, wait.ReadSnapshot.Start(clk), storagestore.Operations{}.ByRequestID("alice-1"))
	if err != nil || journal.Found {
		t.Fatalf("a journal row after the refusal: %+v, %v", journal, err)
	}
	if after := entries(); !slices.Equal(after, before) {
		t.Fatalf("the storage path after the refusal = %v, before %v", after, before)
	}

	// The same fixture lets the administrator create it, so the refusal above
	// is what made nothing; after setup a plain user is still 403, not 409.
	if rec := serveAs(h, "POST", "/api/v1/setup/primary-repository", "admin", `{"name":"Primary"}`); rec.Code != 200 {
		t.Fatalf("the administrator: %d %s", rec.Code, rec.Body)
	}
	if rec := serveAs(h, "POST", "/api/v1/setup/primary-repository", "alice", `{"name":"Again"}`); rec.Code != 403 {
		t.Fatalf("a user after setup: %d %s", rec.Code, rec.Body)
	}
	if rec := serveAs(h, "POST", "/api/v1/setup/primary-repository", "admin", `{"name":"Again"}`); rec.Code != 409 {
		t.Fatalf("the administrator after setup: %d %s", rec.Code, rec.Body)
	}
}
