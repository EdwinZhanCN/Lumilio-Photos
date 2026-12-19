package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/asset/compose"
	"lumilio.dev/server/internal/asset/ops"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

func TestAssetIsWiredAtItsBatchAndRegistersNoSchema(t *testing.T) {
	found := false
	for _, w := range sortedWirings() {
		if w.Unit == "asset-svc" {
			found = w.Batch == 23
		}
	}
	if !found {
		t.Error("asset-svc is not wired at batch 23")
	}
	for _, e := range schemaTable {
		if e.name == "asset-svc" {
			t.Error("asset-svc has no table, so no schema")
		}
	}
}

// Amendment 483: the wiring registers the twelve operations through huma, and
// adds no loop, step or source.
func TestAssetWiringRegistersTheTwelveOperations(t *testing.T) {
	g := &Gen{Catalog: &catalog.Catalog{}, Coordinator: access.New(clock.NewFake(time.Time{}))}
	if err := wireAsset(g); err != nil {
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
	const base = "/api/v1/assets"
	want := []string{
		"DELETE " + base + "/{id}/tags/{tagId}", "GET " + base + "/tags", "GET " + base + "/{id}", "GET " + base + "/{id}/exif",
		"GET " + base + "/{id}/tags", "POST " + base + "/{id}/reprocess", "POST " + base + "/{id}/tags", "PUT " + base + "/{id}",
		"PUT " + base + "/{id}/description", "PUT " + base + "/{id}/like", "PUT " + base + "/{id}/rating", "PUT " + base + "/{id}/rating-and-like",
	}
	if !slices.Equal(got, want) {
		t.Errorf("operations = %v, want %v", got, want)
	}
	if len(g.loops) != 0 || len(g.steps) != 0 || len(g.sources) != 0 {
		t.Errorf("the unit adds no loop, step or source: %v %v %v", g.loops, g.steps, g.sources)
	}
}

// The routes run over the generation's catalog and every registered schema:
// the gates and the access order are the old ones over a real reader and
// writer, and a request for an Asset that is not there is 404 before anything
// else. The statements themselves are held by asset/compose's storage tests,
// over the schemas of the units asset-svc is built after.
func TestAssetWiringServesTheRoutesOverTheGenerationCatalog(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	cat, err := catalog.Open(wait.WriteBackground.Start(clk), catalog.Config{
		Path: filepath.Join(t.TempDir(), "state", "catalog.sqlite3"), Schemas: orderedSchemas(), Clock: clk, IDs: &id.Sequence{},
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = cat.Close(wait.Shutdown.Start(clk)) })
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

	h := assetHandler(t, clk, cat, map[string]httpapi.Principal{"a": {User: adminID, Admin: true}, "alice": {User: aliceID}})

	for _, as := range []string{"alice", "a"} {
		if rec := serveAs(h, "GET", "/api/v1/assets/tags", as, ""); rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"tags":[]}` {
			t.Errorf("vocabulary as %q: %d %s", as, rec.Code, rec.Body)
		}
	}
	// Amendment 567: an anonymous caller, and one whose token the verifier
	// refuses, is refused the vocabulary.
	for _, as := range []string{"", "junk"} {
		if rec := serveAs(h, "GET", "/api/v1/assets/tags", as, ""); rec.Code != 401 || !strings.Contains(rec.Body.String(), "auth/authentication-required") {
			t.Errorf("vocabulary as %q: %d %s", as, rec.Code, rec.Body)
		}
	}
	unknown := "/api/v1/assets/" + id.Nth(777).String()
	for _, c := range []struct {
		method, path, as, body string
		want                   int
	}{
		{"GET", unknown, "", "", 404},
		{"GET", unknown, "alice", "", 404},
		{"GET", unknown + "/exif", "a", "", 404},
		{"GET", unknown + "/tags", "", "", 404},
		{"PUT", unknown, "", `{}`, 404},
		{"PUT", unknown + "/rating", "", `{"rating":1}`, 404},
		{"PUT", unknown + "/like", "alice", `{"liked":true}`, 404},
		{"PUT", unknown + "/rating-and-like", "alice", `{}`, 404},
		{"PUT", unknown + "/description", "alice", `{"description":"d"}`, 404},
		{"POST", unknown + "/tags", "alice", `{"tag_name":"x"}`, 404},
		{"DELETE", unknown + "/tags/4", "alice", "", 404},
		{"POST", unknown + "/reprocess", "alice", "", 404},
		{"PUT", unknown + "/rating", "alice", `{"rating":9}`, 400},
		{"POST", unknown + "/tags", "alice", `{"tag_name":""}`, 400},
		{"DELETE", unknown + "/tags/paris", "alice", "", 400},
		{"POST", unknown + "/reprocess", "", `{"tasks":["queue"]}`, 400},
		{"PUT", unknown, "alice", ``, 400},
	} {
		if rec := serveAs(h, c.method, c.path, c.as, c.body); rec.Code != c.want {
			t.Errorf("%s %s as %q: %d %s, want %d", c.method, c.path, c.as, rec.Code, rec.Body, c.want)
		}
	}
}

// The configuration the wiring hands the write operations is the generation's:
// the Stamper of its own Coordinator, without which the reprocess's handle
// carries the zero Cutover and is refused busy once the Repository has a
// committed barrier, and another Coordinator's sequence would be refused or
// admitted regardless of this generation's commits (DESIGN 11, amendment 530).
func TestAssetWiringPassesTheGenerationsValuesThrough(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	coord := access.New(clk)
	g := &Gen{Clock: clk, IDs: &id.Sequence{}, Catalog: &catalog.Catalog{Reader: &catalog.Reader{}}, Coordinator: coord,
		Reads: repofs.NewReads(repofs.Env{Admit: coord, IDs: &id.Sequence{}})}
	cfg := assetConfig(g)
	if cfg.Stamper == (access.Stamper{}) || cfg.Stamper != coord.Stamper() || cfg.Stamper == access.New(clk).Stamper() {
		t.Error("the stamper is not the generation's coordinator's")
	}
	if cfg.Activities != ops.Activities(coord) {
		t.Error("the activity registry is not the generation's coordinator")
	}
	if cfg.Clock != g.Clock || cfg.IDs != g.IDs || cfg.Reader != g.Catalog.Reader || cfg.Reads != ops.Originals(g.Reads) || cfg.Catalog == nil {
		t.Error("the clock, the identifiers, the reader, the reads or the catalog is not the generation's")
	}
}

// assetHandler binds asset-svc's routes over cat, the tokens naming the
// signed-in callers.
func assetHandler(t *testing.T, clk *clock.Fake, cat *catalog.Catalog, tokens map[string]httpapi.Principal) http.Handler {
	t.Helper()
	coordinator := access.New(clk)
	g := &Gen{Clock: clk, IDs: &id.Sequence{}, Catalog: cat, Foreground: cat.Writer, Background: cat.Writer.Background(),
		Coordinator: coordinator, Reads: repofs.NewReads(repofs.Env{Admit: coordinator, IDs: &id.Sequence{}})}
	if err := wireAsset(g); err != nil {
		t.Fatal(err)
	}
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
	return h
}

// A user's tag vocabulary holds only the tags on the user's own Assets, an
// administrator's every definition, one no Asset carries included (amendment
// 567, B3 fixed: the old route read every owner's for every caller;
// browse-owner-scope "bob's tag vocabulary").
func TestAssetWiringScopesTheTagVocabularyToTheCaller(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	cat, err := catalog.Open(wait.WriteBackground.Start(clk), catalog.Config{
		Path: filepath.Join(t.TempDir(), "state", "catalog.sqlite3"), Schemas: orderedSchemas(), Clock: clk, IDs: &id.Sequence{},
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = cat.Close(wait.Shutdown.Start(clk)) })
	users := map[string]owner.UserID{}
	for _, name := range []string{"admin", "alice", "bob"} {
		users[name] = browseMust(t, clk, cat, authstore.Users{}.Register(authstore.Registration{Username: name, PasswordHash: "h", UserHandle: []byte("handle-" + name)})).User.ID
	}
	loc := browseMust(t, clk, cat, storagestore.Locations{}.EnsureDefault(storagestore.NewLocation{ID: id.Nth(1001), Name: "Default", Path: "/data"}))
	repo := browseMust(t, clk, cat, storagestore.Repositories{}.CreatePrimary(storagestore.NewRepository{
		ID: id.Nth(2000), Name: "primary", Path: "/data/primary", Location: loc.Location.ID,
		Rules: storage.VolumeRules{Case: "sensitive", Norm: "nfc"}, Event: storage.RoleOnCreatePrimary, Role: storage.RolePrimary,
	})).ID
	// One tag on each user's photo, and "unused", which was alice's and is now
	// on no Asset.
	for _, p := range []struct{ user, name, tag string }{{"alice", "a.jpg", "alices-tag"}, {"bob", "b.jpg", "bobs-tag"}} {
		sc := owner.Of(users[p.user])
		in := browseMust(t, clk, cat, bind(assetstoretest.Insert, assetstoretest.Fixture{Owner: users[p.user], Repository: repo, Name: p.name, Type: asset.Photo}))
		browseMust(t, clk, cat, compose.Tags{}.Add(sc, in.Asset, p.tag))
		if p.user == "alice" {
			unused := browseMust(t, clk, cat, compose.Tags{}.Add(sc, in.Asset, "unused"))
			browseMust(t, clk, cat, compose.Tags{}.Remove(sc, in.Asset, unused.ID))
		}
	}
	h := assetHandler(t, clk, cat, map[string]httpapi.Principal{
		"a": {User: users["admin"], Admin: true}, "alice": {User: users["alice"]}, "bob": {User: users["bob"]},
	})
	names := func(as string) []string {
		rec := serveAs(h, "GET", "/api/v1/assets/tags", as, "")
		if rec.Code != 200 {
			t.Fatalf("vocabulary as %q: %d %s", as, rec.Code, rec.Body)
		}
		var got struct {
			Tags []struct {
				Name string `json:"tag_name"`
			} `json:"tags"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("vocabulary as %q: %v", as, err)
		}
		var out []string
		for _, tg := range got.Tags {
			out = append(out, tg.Name)
		}
		return out
	}
	for as, want := range map[string][]string{
		"alice": {"alices-tag"},
		"bob":   {"bobs-tag"},
		"a":     {"alices-tag", "bobs-tag", "unused"},
	} {
		if got := names(as); !slices.Equal(got, want) {
			t.Errorf("vocabulary as %q: %v, want %v", as, got, want)
		}
	}
}
