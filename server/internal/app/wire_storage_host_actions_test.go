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
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/storage"
	storageops "lumilio.dev/server/internal/storage/ops"
	storagestore "lumilio.dev/server/internal/storage/store"
)

func TestStorageHostActionsIsWiredAtItsBatch(t *testing.T) {
	found := false
	for _, w := range sortedWirings() {
		if w.Unit == "storage-host-actions" {
			found = w.Batch == 25
		}
	}
	if !found {
		t.Error("storage-host-actions is not wired at batch 25")
	}
}

// hostActionsGen is a generation with the storage service provided, over a real
// catalog.
func hostActionsGen(t *testing.T) (*Gen, *storageops.Service, *catalog.Catalog) {
	t.Helper()
	clk := clock.System()
	cat, err := catalog.Open(wait.WriteBackground.Start(clk), catalog.Config{
		Path: filepath.Join(t.TempDir(), "state", "catalog.sqlite3"), Schemas: orderedSchemas(), Clock: clk, IDs: &id.Sequence{},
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
	return g, st, cat
}

// Amendment 483: the wiring registers the six operations through huma, and
// the slot-6 step.
func TestStorageHostActionsWiringRegistersTheSixOperationsAndTheSlotSixStep(t *testing.T) {
	g, _, _ := hostActionsGen(t)
	if err := wireStorageHostActions(g); err != nil {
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
	const base = "/api/v1/storage/native-"
	want := []string{
		"GET " + base + "capability", "GET " + base + "tasks", "GET " + base + "tasks/{id}",
		"POST " + base + "tasks", "POST " + base + "tasks/{id}/cancel", "POST " + base + "tasks/{id}/resolve",
	}
	if !slices.Equal(got, want) {
		t.Errorf("operations = %v, want %v", got, want)
	}
	steps := 0
	for _, s := range g.steps {
		if s.name == "host-actions" {
			steps++
			if s.n != StepSettle {
				t.Errorf("host-actions is at slot %d, want %d", s.n, StepSettle)
			}
		}
	}
	if steps != 1 {
		t.Fatalf("%d host-actions steps", steps)
	}
}

// bindHostActions is the HTTP edge over what the wiring registered in g, for
// administrators named by their tokens.
func bindHostActions(t *testing.T, g *Gen, regs []httpapi.Registration, tokens map[string]httpapi.Principal) http.Handler {
	t.Helper()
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
		Host:   httpapi.HostInterface{Token: g.hostToken, Routes: g.hostRoutes},
		Reader: g.Catalog.Reader, Clock: g.Clock, IDs: &id.Sequence{},
	})
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	return h
}

// The resolve and the cancel raise their event as the calling administrator
// over the production catalog, so the store's refusals decide the answer in the
// old order (legacy hostactions.go:184-207, amendment 534): a task that is not
// there is 404, another administrator's 403, and the owner's cancel settles it.
func TestStorageHostActionsResolveAndCancelAreTheStoresOwnerRefusals(t *testing.T) {
	g, _, cat := hostActionsGen(t)
	if err := wireStorageHostActions(g); err != nil {
		t.Fatal(err)
	}
	var regs []httpapi.Registration
	for _, reg := range g.registrations {
		regs = append(regs, reg.register)
	}
	user := func(name string) owner.UserID {
		got, err := catalog.Transact(g.Foreground, wait.WriteForeground.Start(g.Clock), authstore.Users{}.Register(authstore.Registration{
			Username: name, PasswordHash: "h", UserHandle: []byte("handle-" + name),
		}))
		if err != nil {
			t.Fatalf("register %s: %v", name, err)
		}
		return got.User.ID
	}
	first, second := user("first"), user("second")
	tokens := map[string]httpapi.Principal{"a1": {User: first, Admin: true}, "a9": {User: second, Admin: true}}
	h := bindHostActions(t, g, regs, tokens)
	uid := int64(first)
	made, err := catalog.Transact(g.Foreground, wait.WriteForeground.Start(g.Clock), storagestore.HostActions{}.Create(storage.HostActionCreate{
		RequestID: "k-1", Kind: storage.HostActionOpenRepository, Actor: "web:user:1", ActorUserID: &uid, Summary: storage.HostActionSummary{Name: "External"},
	}, strings.Repeat("n", 32)))
	if err != nil {
		t.Fatal(err)
	}
	own := "/api/v1/storage/native-tasks/" + made.Action.ActionID
	unknown := "/api/v1/storage/native-tasks/" + id.Nth(9001).String()
	for _, c := range []struct {
		path, as, body string
		want           int
	}{
		{unknown + "/resolve", "a1", `{"resolution":"confirm_risk"}`, 404},
		{unknown + "/cancel", "a1", "", 404},
		{own + "/resolve", "a9", `{"resolution":"confirm_risk"}`, 403},
		{own + "/cancel", "a9", "", 403},
		{own + "/resolve", "a1", `{"resolution":"confirm_risk"}`, 409},
		{own + "/cancel", "a1", "", 200},
		{own + "/cancel", "a1", "", 409},
	} {
		if rec := serveAs(h, "POST", c.path, c.as, c.body); rec.Code != c.want {
			t.Errorf("POST %s as %s: %d %s, want %d", c.path, c.as, rec.Code, rec.Body, c.want)
		}
	}
	got, err := catalog.View(cat.Reader, wait.ReadSnapshot.Start(g.Clock), storagestore.HostActions{}.ByID(made.Action.ActionID, g.Clock.Now()))
	if err != nil || !got.Found || got.Action.State != storage.HostActionCancelled {
		t.Fatalf("the task after the owner's cancel = %+v %v, want cancelled", got.Action, err)
	}
}

// The `reconnect_storage_location` row a crash left is settled by storage's own
// step 4, through the recoverer this wiring registers for the kind: the
// Location is at the new path, so the row is finished. Without the recoverer the
// row stays running.
func TestStorageHostActionsRegistersTheLocationReconnectRecoverer(t *testing.T) {
	g, st, cat := hostActionsGen(t)
	if err := wireStorageHostActions(g); err != nil {
		t.Fatal(err)
	}
	clk := g.Clock
	lc := g.FS.Lifecycle
	lid := id.Nth(3001)
	newRoot := t.TempDir()
	rm, err := repofs.NewRootMarker(lid, "Archive", clk.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := lc.WriteRootMarker(newRoot, rm); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.Transact(g.Foreground, wait.WriteBackground.Start(clk), storagestore.Locations{}.AddExternal(storagestore.NewLocation{ID: lid, Name: "Archive", Path: newRoot})); err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]any{"storage_location_id": lid.String(), "old_path": filepath.Join(t.TempDir(), "old"), "new_path": newRoot})
	state, _ := json.Marshal(map[string]any{"storage_location_id": lid.String()})
	began, err := catalog.Transact(g.Foreground, wait.WriteBackground.Start(clk), storagestore.Operations{}.Begin(storagestore.BeginRequest{
		RequestID: "crash", Kind: storage.KindReconnectStorage, Payload: payload, Actor: "web:user:1",
		TargetType: "storage_location", TargetID: lid.String(), State: state,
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
	if !got.Found || got.Row.Status != storage.StatusCompleted {
		t.Fatalf("the reconnect row after storage's step 4 = %+v, want completed", got.Row)
	}
}

// With a host token the whole of a native task runs: an administrator asks for
// it over the API, the Desktop finds it on the host interface and runs it on
// the folder picked there, and the administrator reads the outcome, without the
// path or the nonce.
func TestStorageHostActionsRunOverTheHostInterface(t *testing.T) {
	const token = "0123456789abcdef0123456789abcdef"
	serve := func(t *testing.T, hostToken string) (func(method, path, token, body string) *httptest.ResponseRecorder, *catalog.Catalog) {
		g, _, cat := hostActionsGen(t)
		g.hostToken = hostToken
		if err := wireStorageHostActions(g); err != nil {
			t.Fatal(err)
		}
		u, err := catalog.Transact(g.Foreground, wait.WriteForeground.Start(g.Clock), authstore.Users{}.Register(authstore.Registration{
			Username: "ann", PasswordHash: "h", UserHandle: []byte("handle"),
		}))
		if err != nil {
			t.Fatal(err)
		}
		var regs []httpapi.Registration
		for _, reg := range g.registrations {
			regs = append(regs, reg.register)
		}
		h := bindHostActions(t, g, regs, map[string]httpapi.Principal{"ann": {User: u.User.ID, Admin: true}})
		return func(method, path, token, body string) *httptest.ResponseRecorder {
			r := httptest.NewRequest(method, path, strings.NewReader(body))
			r.RemoteAddr = "127.0.0.1:4000"
			r.Header.Set("Authorization", "Bearer "+token)
			r.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			return rec
		}, cat
	}
	const public, internal = "/api/v1/storage/native-", "/internal/v1/storage/tasks"

	t.Run("no host", func(t *testing.T) {
		call, _ := serve(t, "")
		if rec := call("GET", public+"capability", "ann", ""); rec.Body.String() != "{\"available\":false}\n" {
			t.Errorf("capability: %d %s", rec.Code, rec.Body)
		}
		if rec := call("POST", public+"tasks", "ann", `{"kind":"authorize_storage_location"}`); rec.Code != 409 {
			t.Errorf("create: %d %s", rec.Code, rec.Body)
		}
		if rec := call("GET", internal, token, ""); rec.Code != 404 {
			t.Errorf("host interface: %d %s", rec.Code, rec.Body)
		}
	})

	call, cat := serve(t, token)
	if rec := call("GET", public+"capability", "ann", ""); rec.Body.String() != "{\"available\":true}\n" {
		t.Errorf("capability: %d %s", rec.Code, rec.Body)
	}
	if rec := call("GET", internal, "ann", ""); rec.Code != 401 {
		t.Errorf("an administrator on the host interface: %d %s", rec.Code, rec.Body)
	}
	made := call("POST", public+"tasks", "ann", `{"kind":"authorize_storage_location","name":"Archive"}`)
	if made.Code != 200 {
		t.Fatalf("create: %d %s", made.Code, made.Body)
	}
	var list struct {
		Tasks []struct{ ID, Nonce, Kind, Actor, Name string }
	}
	rec := call("GET", internal, token, "")
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list.Tasks) != 1 {
		t.Fatalf("waiting: %d %s %v", rec.Code, rec.Body, err)
	}
	task := list.Tasks[0]
	if task.Kind != "authorize_storage_location" || task.Actor != "ann" || task.Name != "Archive" {
		t.Errorf("task %+v", task)
	}
	parent, err := filepath.EvalSymlinks(t.TempDir()) // macOS: /var is a link
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(parent, "photos")
	if err := os.MkdirAll(filepath.Join(folder, "kept"), 0o755); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]string{"nonce": task.Nonce, "path": folder})
	if rec := call("POST", internal+"/"+task.ID+"/execute", token, string(body)); rec.Code != 200 || rec.Body.String() != `{"status":"succeeded"}` {
		t.Fatalf("execute: %d %s", rec.Code, rec.Body)
	}
	got := call("GET", public+"tasks/"+task.ID, "ann", "")
	if got.Code != 200 || !strings.Contains(got.Body.String(), `"status":"succeeded"`) ||
		strings.Contains(got.Body.String(), folder) || strings.Contains(got.Body.String(), task.Nonce) {
		t.Errorf("the administrator reads %d %s", got.Code, got.Body)
	}
	locations, err := catalog.View(cat.Reader, wait.ReadSnapshot.Start(clock.System()), storagestore.Locations{}.List())
	if err != nil || len(locations) != 1 || locations[0].Path != folder || locations[0].Name != "Archive" {
		t.Errorf("locations %+v %v", locations, err)
	}
}
