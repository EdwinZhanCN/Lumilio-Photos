package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

func TestBrowseIsWiredAtItsBatchAndRegistersNoSchema(t *testing.T) {
	found := false
	for _, w := range sortedWirings() {
		if w.Unit == "browse" {
			found = w.Batch == 20
		}
	}
	if !found {
		t.Error("browse is not wired at batch 20")
	}
	for _, e := range schemaTable {
		if e.name == "browse" {
			t.Error("browse has no table, so no schema")
		}
	}
}

func TestBrowseWiringRegistersTheSixteenRoutes(t *testing.T) {
	g := &Gen{}
	if err := wireBrowse(g); err != nil {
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
		"GET /api/v1/assets/featured", "GET /api/v1/assets/filter-options", "GET /api/v1/assets/folders", "GET /api/v1/assets/folders/summary",
		"GET /api/v1/assets/liked", "GET /api/v1/assets/map-points", "GET /api/v1/assets/rating/{rating}", "GET /api/v1/assets/tag-summaries",
		"GET /api/v1/assets/types", "GET /api/v1/stats/available-years", "GET /api/v1/stats/camera-lens", "GET /api/v1/stats/daily-activity",
		"GET /api/v1/stats/focal-length", "GET /api/v1/stats/time-distribution", "POST /api/v1/assets/list", "POST /api/v1/assets/timeline",
	}
	if !slices.Equal(got, want) {
		t.Errorf("routes = %v, want %v", got, want)
	}
	if len(g.loops) != 0 || len(g.steps) != 0 {
		t.Errorf("the unit adds no loop or startup step: %v %v", g.loops, g.steps)
	}
}

// The routes run over the generation's catalog and every registered schema: the
// statements of a list, a timeline, the collections and the statistics are
// valid against the whole catalog, an empty library answers empty, and the
// scope each caller reads in is the old server's.
func TestBrowseWiringServesTheRoutesOverTheGenerationCatalog(t *testing.T) {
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

	h := browseHandler(t, clk, cat, map[string]httpapi.Principal{"a": {User: adminID, Admin: true}, "u": {User: aliceID}})
	repo := id.Nth(40).String()
	body := func(rec *httptest.ResponseRecorder) string { return strings.TrimSpace(rec.Body.String()) }
	for _, token := range []string{"u", "a"} {
		for _, expanded := range []string{"expanded", "collapsed"} {
			rec := serveAs(h, "POST", "/api/v1/assets/list", token, `{"stack_mode":"`+expanded+`","filter":{"repository_id":"`+repo+`","tag_name":"x","stack":{"membership":"stacked"},"folder_path":"a"}}`)
			if rec.Code != 200 || !strings.Contains(body(rec), `"total_visible":0`) || !strings.Contains(body(rec), `"total_files":0`) {
				t.Errorf("list as %q (%s): %d %s", token, expanded, rec.Code, rec.Body)
			}
			rec = serveAs(h, "POST", "/api/v1/assets/timeline", token, `{"stack_mode":"`+expanded+`","sort_by":"recently_added"}`)
			if rec.Code != 200 || body(rec) != `{"buckets":[],"total_visible":0}` {
				t.Errorf("timeline as %q (%s): %d %s", token, expanded, rec.Code, rec.Body)
			}
		}
	}
	for path, want := range map[string]string{
		"/assets/featured?seed=x":                       `"assets":[]`,
		"/assets/filter-options":                        `{"camera_models":[],"lenses":[]}`,
		"/assets/folders":                               `{"folders":[],"parent_path":""}`,
		"/assets/folders/summary?repository_id=" + repo: `"asset_count":0`,
		"/assets/map-points":                            `"points":[]`,
		"/assets/tag-summaries":                         `{"tags":[]}`,
		"/assets/types":                                 `{"types":["PHOTO","VIDEO","AUDIO"]}`,
		"/stats/available-years":                        `{"years":[],"counts":[]}`,
		"/stats/camera-lens":                            `{"data":[],"total":0}`,
		"/stats/daily-activity":                         `{"data":[]}`,
		"/stats/focal-length":                           `{"data":[],"total":0}`,
		"/stats/time-distribution?type=monthly":         `"data":[]`,
	} {
		if rec := serveAs(h, "GET", "/api/v1"+path, "u", ""); rec.Code != 200 || !strings.Contains(body(rec), want) {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body)
		}
		// Every route but types needs a signed-in caller (amendment 567); an
		// unknown token is anonymous on these OptionalUser routes.
		for _, token := range []string{"", "junk"} {
			rec := serveAs(h, "GET", "/api/v1"+path, token, "")
			if path == "/assets/types" {
				if rec.Code != 200 || body(rec) != want {
					t.Errorf("%s as %q: %d %s", path, token, rec.Code, rec.Body)
				}
				continue
			}
			if rec.Code != http.StatusUnauthorized || !strings.Contains(body(rec), `"type":"https://lumilio.org/problems/auth/authentication-required"`) {
				t.Errorf("%s as %q: %d %s", path, token, rec.Code, rec.Body)
			}
		}
	}
	for _, path := range []string{"/assets/list", "/assets/timeline"} {
		for _, token := range []string{"", "junk"} {
			if rec := serveAs(h, "POST", "/api/v1"+path, token, `{"filter":{"event_id":"550e8400-e29b-41d4-a716-446655440000"}}`); rec.Code != http.StatusUnauthorized {
				t.Errorf("%s with an Event as %q: %d %s", path, token, rec.Code, rec.Body)
			}
		}
	}
	for _, path := range []string{"/assets/liked", "/assets/rating/5"} {
		if rec := serveAs(h, "GET", "/api/v1"+path, "", ""); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s anonymous: %d", path, rec.Code)
		}
		if rec := serveAs(h, "GET", "/api/v1"+path, "u", ""); rec.Code != 200 || !strings.Contains(body(rec), `"assets":[]`) {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
	// A place that is not a key, and a Repository that is not a UUID, are bad requests.
	if rec := serveAs(h, "POST", "/api/v1/assets/list", "a", `{"filter":{"place_key":"%%%"}}`); rec.Code != 400 {
		t.Errorf("place key: %d", rec.Code)
	}
	if rec := serveAs(h, "POST", "/api/v1/assets/list", "a", `{"filter":{"repository_id":"primary"}}`); rec.Code != 400 {
		t.Errorf("repository: %d", rec.Code)
	}
	if rec := serveAs(h, "POST", "/api/v1/assets/list", "a", `{"search_type":"psychic"}`); rec.Code != 400 {
		t.Errorf("search type: %d", rec.Code)
	}
}

// browseHandler serves the unit's wiring over cat, with the tokens given; any
// other token is refused by the verifier, so the OptionalUser routes see an
// anonymous caller.
func browseHandler(t *testing.T, clk *clock.Fake, cat *catalog.Catalog, tokens map[string]httpapi.Principal) http.Handler {
	t.Helper()
	g := &Gen{Clock: clk, Catalog: cat, Foreground: cat.Writer, Background: cat.Writer.Background()}
	if err := wireBrowse(g); err != nil {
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

// A user's filter options and statistics hold only the user's own Assets, an
// administrator's every owner's (amendment 567, B3 fixed: the old routes read
// every owner's for every caller; browse-owner-scope "bob's filter options",
// stats-library "years as another user", "camera-lens as another user").
func TestBrowseWiringScopesFilterOptionsAndStatisticsToTheCaller(t *testing.T) {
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
	// alice: one photo, Alice Cam with Alice Lens at 50 mm, taken 2024-03-05
	// 09:00; bob: one photo, Bob Cam with Bob Lens at 35 mm, taken 2023-07-08
	// 17:00.
	for _, p := range []struct {
		user, name, cam, lens string
		focal                 int
		taken                 time.Time
	}{
		{"alice", "a.jpg", "Alice Cam", "Alice Lens", 50, time.Date(2024, 3, 5, 9, 0, 0, 0, time.UTC)},
		{"bob", "b.jpg", "Bob Cam", "Bob Lens", 35, time.Date(2023, 7, 8, 17, 0, 0, 0, time.UTC)},
	} {
		in := browseMust(t, clk, cat, bind(assetstoretest.Insert, assetstoretest.Fixture{Owner: users[p.user], Repository: repo, Name: p.name, Type: asset.Photo, Taken: p.taken}))
		spec := fmt.Sprintf(`{"camera_model":%q,"lens_model":%q,"focal_length":%d}`, p.cam, p.lens, p.focal)
		browseMust(t, clk, cat, bind2(assetstoretest.ApplyMetadata, in.Asset, assetstoretest.Metadata{Specific: json.RawMessage(spec), Taken: &p.taken}))
	}
	h := browseHandler(t, clk, cat, map[string]httpapi.Principal{
		"a": {User: users["admin"], Admin: true}, "alice": {User: users["alice"]}, "bob": {User: users["bob"]},
	})
	answers := map[string]map[string]string{
		"/assets/filter-options": {
			"alice": `{"camera_models":["Alice Cam"],"lenses":["Alice Lens"]}`,
			"bob":   `{"camera_models":["Bob Cam"],"lenses":["Bob Lens"]}`,
			"a":     `{"camera_models":["Alice Cam","Bob Cam"],"lenses":["Alice Lens","Bob Lens"]}`,
		},
		"/stats/available-years": {"alice": `{"years":[2024],"counts":[{"year":2024,"count":1}]}`, "bob": `{"years":[2023],"counts":[{"year":2023,"count":1}]}`, "a": `{"years":[2024,2023],"counts":[{"year":2024,"count":1},{"year":2023,"count":1}]}`},
		"/stats/focal-length": {
			"alice": `{"data":[{"focal_length":50,"count":1}],"total":1}`,
			"bob":   `{"data":[{"focal_length":35,"count":1}],"total":1}`,
		},
		"/stats/camera-lens": {
			"alice": `{"data":[{"camera_model":"Alice Cam","lens_model":"Alice Lens","count":1}],"total":1}`,
			"bob":   `{"data":[{"camera_model":"Bob Cam","lens_model":"Bob Lens","count":1}],"total":1}`,
		},
		"/stats/daily-activity?start_date=2023-01-01&end_date=2024-12-31": {
			"alice": `{"data":[{"date":"2024-03-05","count":1}]}`,
			"bob":   `{"data":[{"date":"2023-07-08","count":1}]}`,
			"a":     `{"data":[{"date":"2023-07-08","count":1},{"date":"2024-03-05","count":1}]}`,
		},
	}
	for path, byCaller := range answers {
		for token, want := range byCaller {
			if rec := serveAs(h, "GET", "/api/v1"+path, token, ""); rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != want {
				t.Errorf("%s as %s: %d %s, want %s", path, token, rec.Code, rec.Body, want)
			}
		}
	}
	// Two counts in the administrator's focal lengths and camera-lens pairs,
	// and the hours and months of each owner's one photo only.
	for path, want := range map[string]string{"/stats/focal-length": `"total":2`, "/stats/camera-lens": `"total":2`} {
		if rec := serveAs(h, "GET", "/api/v1"+path, "a", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s as admin: %d %s", path, rec.Code, rec.Body)
		}
	}
	for token, wantHours := range map[string]int64{"alice": 1, "bob": 1, "a": 2} {
		for _, kind := range []string{"hourly", "monthly"} {
			rec := serveAs(h, "GET", "/api/v1/stats/time-distribution?type="+kind, token, "")
			var got struct {
				Data []struct {
					Label string `json:"label"`
					Count int64  `json:"count"`
				} `json:"data"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &got); rec.Code != 200 || err != nil {
				t.Fatalf("%s as %s: %d %s", kind, token, rec.Code, rec.Body)
			}
			var sum int64
			for _, b := range got.Data {
				sum += b.Count
			}
			if sum != wantHours {
				t.Errorf("%s as %s counts %d, want %d: %s", kind, token, sum, wantHours, rec.Body)
			}
		}
	}
}

// browseMust commits x on cat's writer or fails the test.
func browseMust[T any](t *testing.T, clk *clock.Fake, cat *catalog.Catalog, x db.Write[T]) T {
	t.Helper()
	v, err := catalog.Transact(cat.Writer, wait.WriteForeground.Start(clk), x)
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	return v
}

// bind2 is bind for a write of two arguments.
func bind2[Tx, A, B, R any](f func(Tx, A, B) (R, error), a A, b B) func(Tx) (R, error) {
	return func(tx Tx) (R, error) { return f(tx, a, b) }
}
