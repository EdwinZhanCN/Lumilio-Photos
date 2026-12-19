package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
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
	lumenops "lumilio.dev/server/internal/lumen/ops"
	"lumilio.dev/server/internal/settings"
	settingsops "lumilio.dev/server/internal/settings/ops"
)

// Amendment 437: the schema of album is registered at its batch, after the
// schemas whose tables it references (assets, users) and names (the stage rows
// and the predictions), and the wiring is the unit's own.
func TestAlbumSchemaRegisteredAtItsBatch(t *testing.T) {
	requireSchema(t, "album", 19, "albums", "album_assets")
	found := false
	for _, w := range sortedWirings() {
		if w.Unit == "album" {
			found = w.Batch == 19
		}
	}
	if !found {
		t.Error("album is not wired at batch 19")
	}
	batch := func(name string) int { b, _ := registeredSchema(t, name); return b }
	for _, earlier := range []string{"auth", "asset", "pipeline", "species"} {
		if batch(earlier) >= batch("album") {
			t.Errorf("schema %s (batch %d) is not before album (batch %d)", earlier, batch(earlier), batch("album"))
		}
	}
}

func TestAlbumWiringNeedsTheSettingsServiceAndTheInferenceClient(t *testing.T) {
	err := wireAlbum(&Gen{})
	if err == nil || !strings.Contains(err.Error(), "nothing provides *ops.Service") {
		t.Fatalf("wireAlbum with no settings service = %v", err)
	}
	g := &Gen{}
	if err := Provide[*settingsops.Service](g, &settingsops.Service{}); err != nil {
		t.Fatal(err)
	}
	if err := wireAlbum(g); err == nil || !strings.Contains(err.Error(), "nothing provides ops.Client") {
		t.Fatalf("wireAlbum with no inference client = %v", err)
	}
}

// A node that offers every task, for a generation whose integration is on.
type offering struct{ lumenops.Disabled }

func (offering) Available(string) bool { return true }

// albumRig wires the album unit over a real catalog of every registered schema, with
// the settings service and an inference client, and serves its routes behind the
// gates (the user of token "u" is the registered one, the administrator's is "a").
type albumRig struct {
	t        *testing.T
	cat      *catalog.Catalog
	clk      clock.Clock
	settings *settingsops.Service
	user     owner.UserID
	admin    owner.UserID
}

func newAlbumRig(t *testing.T) *albumRig {
	t.Helper()
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	cat, err := catalog.Open(wait.WriteBackground.Start(clk), catalog.Config{
		Path: filepath.Join(t.TempDir(), "state", "catalog.sqlite3"), Schemas: orderedSchemas(), Clock: clk, IDs: &id.Sequence{},
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = cat.Close(wait.Shutdown.Start(clk)) })
	r := &albumRig{t: t, cat: cat, clk: clk}
	reg := func(name string) owner.UserID {
		got, err := catalog.Transact(cat.Writer, wait.WriteForeground.Start(clk), authstore.Users{}.Register(authstore.Registration{
			Username: name, PasswordHash: "h", UserHandle: []byte("handle-" + name),
		}))
		if err != nil {
			t.Fatalf("register %s: %v", name, err)
		}
		return got.User.ID
	}
	r.admin, r.user = reg("admin"), reg("user")
	r.settings = settingsops.New(settingsops.Config{Catalog: settingsops.NewCatalog(cat.Reader, cat.Writer), Clock: clk})
	return r
}

func (r *albumRig) handler(client lumenops.Client) http.Handler {
	r.t.Helper()
	g := &Gen{Clock: r.clk, Catalog: r.cat, Foreground: r.cat.Writer, Background: r.cat.Writer.Background()}
	if err := Provide(g, r.settings); err != nil {
		r.t.Fatal(err)
	}
	if err := Provide(g, client); err != nil {
		r.t.Fatal(err)
	}
	if err := wireAlbum(g); err != nil {
		r.t.Fatal(err)
	}
	tokens := map[string]httpapi.Principal{"a": {User: r.admin, Admin: true}, "u": {User: r.user}}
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
		Reader: r.cat.Reader, Clock: r.clk, IDs: &id.Sequence{},
	})
	if err != nil {
		r.t.Fatalf("bind: %v", err)
	}
	return h
}

func serveAs(h http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// The wiring serves the thirteen operations of the unit.
func TestAlbumWiringRegistersTheThirteenRoutes(t *testing.T) {
	g := &Gen{}
	if err := Provide(g, &settingsops.Service{}); err != nil {
		t.Fatal(err)
	}
	if err := Provide[lumenops.Client](g, lumenops.Disabled{}); err != nil {
		t.Fatal(err)
	}
	g.Catalog = &catalog.Catalog{}
	if err := wireAlbum(g); err != nil {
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
		"DELETE /api/v1/albums/{id}", "DELETE /api/v1/albums/{id}/assets/{assetId}", "GET /api/v1/albums", "GET /api/v1/albums/{id}",
		"GET /api/v1/albums/{id}/assets", "GET /api/v1/assets/{id}/albums", "GET /api/v1/users", "POST /api/v1/albums",
		"POST /api/v1/albums/{id}/assets/{assetId}", "POST /api/v1/albums/{id}/bioclip/rebuild", "POST /api/v1/assets/{id}/albums/{albumId}",
		"PUT /api/v1/albums/{id}", "PUT /api/v1/albums/{id}/assets/{assetId}/position",
	}
	if !slices.Equal(got, want) {
		t.Errorf("routes = %v, want %v", got, want)
	}
	if len(g.loops) != 0 || len(g.steps) != 0 {
		t.Errorf("the unit adds no loop or startup step: %v %v", g.loops, g.steps)
	}
}

// The routes run over the generation's catalog: a write on the foreground
// writer, a read on the reader, the ML switches of the settings service and the
// client's answer decide whether BioCLIP is available, and the user list counts
// the albums through the same catalog.
func TestAlbumWiringServesTheRoutesOverTheGenerationCatalog(t *testing.T) {
	r := newAlbumRig(t)
	on := r.handler(offering{Disabled: lumenops.Disabled{Clock: r.clk}})
	off := r.handler(lumenops.Disabled{Clock: r.clk})

	rec := serveAs(on, "POST", "/api/v1/albums", "u", `{"album_name":"Birds","album_type":"bio"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"album_name":"Birds"`) {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if rec = serveAs(on, "GET", "/api/v1/albums", "u", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"total":1`) {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	if rec = serveAs(on, "GET", "/api/v1/albums/1", "a", ""); rec.Code != 200 {
		t.Fatalf("an administrator reads another user's album: %d %s", rec.Code, rec.Body)
	}
	// BioCLIP is off in the settings whatever the node offers: unavailable.
	if rec = serveAs(on, "POST", "/api/v1/albums/1/bioclip/rebuild", "u", ""); rec.Code != 503 {
		t.Fatalf("rebuild with BioCLIP off: %d %s", rec.Code, rec.Body)
	}
	enable := true
	if _, err := r.settings.Update(wait.WriteForeground.Start(r.clk), r.admin, settings.Patch{ML: &settings.MLPatch{BioCLIPEnabled: &enable}}); err != nil {
		t.Fatalf("settings: %v", err)
	}
	if rec = serveAs(on, "POST", "/api/v1/albums/1/bioclip/rebuild", "u", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"queued_assets":0`) {
		t.Fatalf("rebuild with BioCLIP on: %d %s", rec.Code, rec.Body)
	}
	// Enabled, but no node offers it.
	if rec = serveAs(off, "POST", "/api/v1/albums/1/bioclip/rebuild", "u", ""); rec.Code != 503 {
		t.Fatalf("rebuild with no node: %d %s", rec.Code, rec.Body)
	}
	if rec = serveAs(on, "PUT", "/api/v1/albums/1", "u", `{"album_name":"Owls"}`); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"album_name":"Owls"`) {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}
	// The administrator's list counts the album of the user.
	rec = serveAs(on, "GET", "/api/v1/users", "a", "")
	if rec.Code != 200 {
		t.Fatalf("users: %d %s", rec.Code, rec.Body)
	}
	var list struct {
		Users []struct {
			Username   string `json:"username"`
			AlbumCount int    `json:"album_count"`
		} `json:"users"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, u := range list.Users {
		counts[u.Username] = u.AlbumCount
	}
	if counts["user"] != 1 || counts["admin"] != 0 || len(counts) != 2 {
		t.Errorf("album counts = %v", counts)
	}
	if rec = serveAs(on, "GET", "/api/v1/users", "u", ""); rec.Code != 403 {
		t.Errorf("a user lists users: %d", rec.Code)
	}
	if rec = serveAs(on, "DELETE", "/api/v1/albums/1", "u", ""); rec.Code != 200 {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
}
