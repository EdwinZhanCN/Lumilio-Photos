package app

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/auth"
	authops "lumilio.dev/server/internal/auth/ops"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/config"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/pipeline"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/repofs/repofstest"
	shareops "lumilio.dev/server/internal/share/ops"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

func TestShareIsWiredAtItsBatch(t *testing.T) {
	found := false
	for _, w := range sortedWirings() {
		if w.Unit == "share" {
			found = w.Batch == 25
		}
	}
	if !found {
		t.Error("share is not wired at batch 25")
	}
}

// The wiring registers the fifteen operations through huma, and adds no
// loop, step or source.
func TestShareWiringRegistersTheFifteenOperations(t *testing.T) {
	g := &Gen{Coordinator: access.New(clock.NewFake(time.Time{})), Catalog: &catalog.Catalog{}}
	g.Config.Auth.SecretKeyFile = filepath.Join(t.TempDir(), "secret.key")
	if err := Provide(g, &authops.Service{}); err != nil {
		t.Fatal(err)
	}
	if err := wireShare(g); err != nil {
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
	const links, pub = "/api/v1/share-links", "/api/v1/public/shares/{token}"
	want := []string{
		"DELETE " + links + "/{id}", "GET " + pub, "GET " + pub + "/assets/{assetId}/original", "GET " + pub + "/assets/{assetId}/thumbnail",
		"GET " + pub + "/assets/{assetId}/web-audio", "GET " + pub + "/assets/{assetId}/web-version", "GET " + pub + "/assets/{assetId}/web-video",
		"GET " + links, "GET " + links + "/{id}",
		"PATCH " + links + "/{id}", "POST " + pub + "/assets/list", "POST " + pub + "/download", "POST " + pub + "/unlock", "POST " + links, "POST " + links + "/{id}/revoke",
	}
	if !slices.Equal(got, want) {
		t.Errorf("operations = %v, want %v", got, want)
	}
	if len(g.loops) != 0 || len(g.steps) != 0 || len(g.sources) != 0 {
		t.Errorf("the unit adds no loop, step or source: %v %v %v", g.loops, g.steps, g.sources)
	}
	// A second wiring of the same generation would hand over the service twice.
	if err := wireShare(g); err == nil {
		t.Error("the service was provided twice")
	}
}

// The configuration the wiring hands the read operations is the generation's:
// the Stamper of its own Coordinator, without which every handle on a shared
// Asset's place carries the zero Cutover and is refused busy once the
// Repository has a committed barrier, and another Coordinator's sequence would
// be refused or admitted regardless of this generation's commits (DESIGN 11,
// amendment 530); and the keys the service makes tokens with.
func TestShareWiringPassesTheGenerationsValuesThrough(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	coord := access.New(clk)
	g := &Gen{Clock: clk, Coordinator: coord}
	keys := shareops.KeysOf("root")
	cfg := shareConfig(g, keys)
	if cfg.Stamper == (access.Stamper{}) || cfg.Stamper != coord.Stamper() || cfg.Stamper == access.New(clk).Stamper() {
		t.Error("the stamper is not the generation's coordinator's")
	}
	if cfg.Clock != g.Clock || cfg.Catalog == nil || !bytes.Equal(cfg.Keys.Hash, keys.Hash) {
		t.Error("the clock, the catalog or the keys are not the generation's")
	}
}

// The routes over a real catalog and Repository: the recorded scenarios
// share-public-read, share-public-refusals, share-snapshot-follows-assets and
// share-links-owner-scope.
func TestShareWiringServesASnapshot(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	cat, err := catalog.Open(wait.WriteBackground.Start(clk), catalog.Config{
		Path: filepath.Join(t.TempDir(), "state", "catalog.sqlite3"), Schemas: orderedSchemas(), Clock: clk, IDs: &id.Sequence{},
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = cat.Close(wait.Shutdown.Start(clk)) })
	reg := func(name string) auth.User {
		got, err := catalog.Transact(cat.Writer, wait.WriteForeground.Start(clk), authstore.Users{}.Register(authstore.Registration{
			Username: name, PasswordHash: "h", UserHandle: []byte("handle-" + name),
		}))
		if err != nil {
			t.Fatalf("register %s: %v", name, err)
		}
		return got.User
	}
	administrator, alice, bob := reg("admin"), reg("alice"), reg("bob")

	fix := repofstest.New(t, "", "")
	loc, err := catalog.Transact(cat.Writer, wait.WriteForeground.Start(clk), storagestore.Locations{}.EnsureDefault(storagestore.NewLocation{ID: fix.Repo.Location, Name: "Default", Path: filepath.Dir(fix.Dir)}))
	if err != nil {
		t.Fatalf("location: %v", err)
	}
	if _, err := catalog.Transact(cat.Writer, wait.WriteForeground.Start(clk), storagestore.Repositories{}.CreatePrimary(storagestore.NewRepository{
		ID: fix.Repo.ID, Name: "primary", Path: fix.Dir, Location: loc.Location.ID, Rules: storage.VolumeRules{Case: "sensitive", Norm: "none"},
		Event: storage.RoleOnCreatePrimary, Role: storage.RolePrimary,
	})); err != nil {
		t.Fatalf("repository: %v", err)
	}
	insert := func(user owner.UserID, name string, typ asset.Type, data string) assetstoretest.Inserted {
		t.Helper()
		fix.Write(t, name, data, 0o644)
		in, err := catalog.Transact(cat.Writer, wait.WriteForeground.Start(clk), bind(assetstoretest.Insert, assetstoretest.Fixture{Owner: user, Repository: fix.Repo.ID, Name: name, Type: typ}))
		if err != nil {
			t.Fatalf("insert %s: %v", name, err)
		}
		return in
	}
	// A list shows only an Asset whose analysis has ended.
	analyzed := func(in assetstoretest.Inserted) {
		t.Helper()
		if _, err := catalog.Transact(cat.Writer, wait.WriteForeground.Start(clk), pipelinestore.Stages{}.Request(pipelinestore.Request{
			Asset: in.Asset, Content: in.Content, Stages: []pipeline.Stage{pipeline.Analyze}, Version: pipeline.Version, Class: pipeline.Interactive,
		})); err != nil {
			t.Fatal(err)
		}
		if _, err := catalog.Transact(cat.Writer, wait.WriteForeground.Start(clk), pipelinestore.Stages{}.Acknowledge(pipelinestore.Ack{
			Identity: pipelinestore.Identity{Asset: in.Asset, Fence: in.Content, Stage: pipeline.Analyze, Version: pipeline.Version, Desired: 1},
		})); err != nil {
			t.Fatal(err)
		}
	}
	original := strings.Repeat("0123456789", 100)
	photoA := insert(alice.ID, "a.jpg", asset.Photo, original)
	photoB := insert(alice.ID, "b.jpg", asset.Photo, "bbbb")
	outside := insert(alice.ID, "c.jpg", asset.Photo, "cccc")
	bobs := insert(bob.ID, "bob.jpg", asset.Photo, "bob bytes")
	for _, in := range []assetstoretest.Inserted{photoA, photoB, outside, bobs} {
		analyzed(in)
	}
	thumb := "RIFFxxxxWEBPthumbnail"
	if _, err := catalog.Transact(cat.Writer, wait.WriteForeground.Start(clk), pipelinestore.Thumbnails{}.Write(pipelinestore.Thumbnail{
		Asset: photoA.Asset, Size: pipeline.Small, Fence: photoA.Content, Version: pipeline.Version, Name: "small.webp",
		MimeType: "image/webp", Repository: fix.Repo.ID,
	})); err != nil {
		t.Fatal(err)
	}
	small, err := repofsArtifact(photoA.Content, "derivatives", "small.webp")
	if err != nil {
		t.Fatal(err)
	}
	fix.Write(t, small, thumb, 0o644)
	// photoA's web version: its large thumbnail; photoB has none.
	if _, err := catalog.Transact(cat.Writer, wait.WriteForeground.Start(clk), pipelinestore.Thumbnails{}.Write(pipelinestore.Thumbnail{
		Asset: photoA.Asset, Size: pipeline.Large, Fence: photoA.Content, Version: pipeline.Version, Name: "large.webp",
		MimeType: "image/webp", Repository: fix.Repo.ID,
	})); err != nil {
		t.Fatal(err)
	}
	large, err := repofsArtifact(photoA.Content, "derivatives", "large.webp")
	if err != nil {
		t.Fatal(err)
	}
	const largeThumb = "RIFFxxxxWEBPlarge"
	fix.Write(t, large, largeThumb, 0o644)

	g := &Gen{Clock: clk, IDs: &id.Sequence{}, Catalog: cat, Foreground: cat.Writer, Background: cat.Writer.Background(),
		Coordinator: access.New(clk), Reads: fix.Reads}
	g.Config.Auth.SecretKeyFile = filepath.Join(t.TempDir(), "secret.key")
	authSvc, err := authops.New(authops.Config{
		Catalog: authops.NewCatalog(cat.Reader, cat.Writer), Clock: clk, Secret: "0123456789abcdef0123456789abcdef",
		Auth: config.AuthConfig{RateLimit: config.AuthRateLimitConfig{Window: time.Minute, IPAttempts: 100, SubjectAttempts: 3, Lockout: time.Minute, MaxEntries: 100}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := Provide(g, authSvc); err != nil {
		t.Fatal(err)
	}
	if err := wireShare(g); err != nil {
		t.Fatal(err)
	}
	principals := map[string]httpapi.Principal{
		"admin": {User: administrator.ID, Admin: true}, "alice": {User: alice.ID}, "bob": {User: bob.ID},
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
				p, ok := principals[token]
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
		Reader: cat.Reader, Reads: fix.Reads, Clock: clk, IDs: &id.Sequence{},
	})
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	call := func(method, path, as string, header map[string]string, body any) (int, http.Header, []byte) {
		t.Helper()
		raw := ""
		if body != nil {
			b, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			raw = string(b)
		}
		rec := serveWith(h, method, path, as, header, raw)
		return rec.Code, rec.Header(), rec.Body.Bytes()
	}
	asJSON := func(b []byte) map[string]any {
		t.Helper()
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatalf("%v in %q", err, b)
		}
		return m
	}
	create := func(as string, body map[string]any) (int, map[string]any) {
		t.Helper()
		code, _, b := call("POST", "/api/v1/share-links", as, nil, body)
		return code, asJSON(b)
	}

	// Creation: the snapshot is the caller's own Assets; the answer carries the token.
	code, made := create("alice", map[string]any{
		"title": "Trip", "source_kind": "asset_snapshot", "asset_ids": []string{photoA.Asset.String(), photoB.Asset.String(), bobs.Asset.String()},
		"allow_download": true, "include_originals": true,
	})
	if code != 200 || made["asset_count"] != float64(2) || made["status"] != "active" {
		t.Fatalf("create = %d %v", code, made)
	}
	token, _ := made["token"].(string)
	if len(token) != 43 {
		t.Fatalf("token = %q", token)
	}
	linkPath := "/api/v1/share-links/" + made["share_id"].(string)
	pub := "/api/v1/public/shares/" + token

	// Another user's links are not found; an administrator manages only their own.
	for _, as := range []string{"bob", "admin"} {
		if code, _, _ := call("GET", linkPath, as, nil, nil); code != 404 {
			t.Errorf("%s reads alice's link = %d", as, code)
		}
		if code, _, _ := call("POST", linkPath+"/revoke", as, nil, nil); code != 404 {
			t.Errorf("%s revokes alice's link = %d", as, code)
		}
	}
	if code, _, _ := call("GET", "/api/v1/share-links", "", nil, nil); code != 401 {
		t.Errorf("anonymous list = %d", code)
	}

	// An administrator shares another owner's Assets; nobody else can.
	if code, m := create("admin", map[string]any{"title": "Bob's", "source_kind": "asset_snapshot", "asset_ids": []string{bobs.Asset.String()}}); code != 200 || m["asset_count"] != float64(1) {
		t.Errorf("administrator's snapshot = %d %v", code, m)
	}
	if code, _ := create("alice", map[string]any{"title": "Bob's", "source_kind": "asset_snapshot", "asset_ids": []string{bobs.Asset.String()}}); code != 400 {
		t.Errorf("a snapshot of another's Asset = %d, want 400", code)
	}
	for name, body := range map[string]map[string]any{
		"no ids":        {"title": "T", "source_kind": "asset_snapshot"},
		"malformed id":  {"title": "T", "source_kind": "asset_snapshot", "asset_ids": []string{"nope"}},
		"album no ref":  {"title": "T", "source_kind": "album"},
		"album text":    {"title": "T", "source_kind": "album", "source_ref": "abc"},
		"album unknown": {"title": "T", "source_kind": "album", "source_ref": "9999"},
		"person":        {"title": "T", "source_kind": "person", "source_ref": "1"},
		"tag":           {"title": "T", "source_kind": "utility_query", "source_ref": "sunset"},
		"pin no ref":    {"title": "T", "source_kind": "pin"},
		"pin malformed": {"title": "T", "source_kind": "pin", "source_ref": "nope"},
	} {
		if code, _ := create("alice", body); code != 400 {
			t.Errorf("%s = %d, want 400", name, code)
		}
	}
	if code, _ := create("alice", map[string]any{"title": "T", "source_kind": "pin", "source_ref": id.Nth(9).String()}); code != 500 {
		t.Errorf("a pin with no resolver = %d, want 500", code)
	}

	// The public side: metadata counts a view, never caches, and shows no owner.
	code, header, body := call("GET", pub, "", nil, nil)
	meta := asJSON(body)
	if code != 200 || header.Get("Cache-Control") != "private, max-age=0, no-store" || meta["title"] != "Trip" || meta["asset_count"] != float64(2) {
		t.Fatalf("metadata = %d %v %v", code, header, meta)
	}
	for _, hidden := range []string{"share_id", "owner_id", "source_kind", "token", "status", "view_count"} {
		if _, ok := meta[hidden]; ok {
			t.Errorf("metadata shows %s", hidden)
		}
	}
	if code, _, _ := call("GET", pub+"%20", "", nil, nil); code != 200 {
		t.Errorf("a token with a trailing space = %d, want 200 (it is trimmed)", code)
	}
	_, _, b := call("GET", linkPath, "alice", nil, nil)
	if got := asJSON(b); got["token"] != token || got["password_set"] != false {
		t.Errorf("the owner reads %v, want the link's token again", got)
	}
	if got := asJSON(b); got["view_count"] != float64(2) || got["last_viewed_at"] == nil {
		t.Errorf("owner's counters after two views = %v", got)
	}
	for _, p := range []string{"/api/v1/public/shares/no-such-token", "/api/v1/public/shares/%20", pub[:len(pub)-1] + "x"} {
		if code, _, _ := call("GET", p, "", nil, nil); code != 404 {
			t.Errorf("%s = %d, want 404", p, code)
		}
	}

	// The list: browse only, in date order, pages bounded.
	code, header, body = call("POST", pub+"/assets/list", "", nil, nil)
	page := asJSON(body)
	if code != 200 || page["total"] != float64(2) || page["limit"] != float64(50) || page["offset"] != float64(0) || header.Get("Cache-Control") != "private, max-age=0, no-store" {
		t.Fatalf("list = %d %v", code, page)
	}
	items, _ := page["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("items = %v", items)
	}
	got := []string{}
	for _, it := range items {
		m := it.(map[string]any)
		got = append(got, m["asset_id"].(string))
		for _, hidden := range []string{"owner_id", "original_filename", "storage_path", "hash"} {
			if _, ok := m[hidden]; ok {
				t.Errorf("list item shows %s", hidden)
			}
		}
	}
	slices.Sort(got)
	if want := []string{photoA.Asset.String(), photoB.Asset.String()}; !slices.Equal(got, want) {
		t.Errorf("listed %v, want %v", got, want)
	}
	if code, _, b := call("POST", pub+"/assets/list", "", nil, map[string]any{"limit": 1, "offset": 1}); code != 200 || len(asJSON(b)["items"].([]any)) != 1 {
		t.Errorf("page 2 = %d %s", code, b)
	}
	if code, _, b := call("POST", pub+"/assets/list", "", nil, map[string]any{"limit": 1, "offset": 50}); code != 200 || len(asJSON(b)["items"].([]any)) != 0 {
		t.Errorf("past the end = %d %s", code, b)
	}

	// Media: the thumbnail, the original with its ranges, and what is outside the share.
	a := "/assets/" + photoA.Asset.String()
	code, header, body = call("GET", pub+a+"/thumbnail?size=small", "", nil, nil)
	if code != 200 || string(body) != thumb || header.Get("Cache-Control") != "private, max-age=300" || header.Get("Content-Type") != "image/webp" {
		t.Errorf("thumbnail = %d %v %q", code, header, body)
	}
	code, header, body = call("GET", pub+a+"/original", "", nil, nil)
	if code != 200 || string(body) != original || header.Get("Cache-Control") != "private, max-age=0, no-store" ||
		header.Get("Content-Disposition") != `attachment; filename="a.jpg"` || header.Get("Content-Type") != "image/jpeg" {
		t.Errorf("original = %d %v", code, header)
	}
	if code, header, body := call("GET", pub+a+"/original", "", map[string]string{"Range": "bytes=0-99"}, nil); code != 206 || header.Get("Content-Range") != "bytes 0-99/1000" || len(body) != 100 {
		t.Errorf("range = %d %v", code, header)
	}
	if code, _, _ := call("GET", pub+a+"/original", "", map[string]string{"Range": "bytes=999999-"}, nil); code != 416 {
		t.Errorf("unsatisfiable range = %d", code)
	}
	if code, _, _ := call("HEAD", pub+a+"/original", "", nil, nil); code != 404 {
		t.Errorf("HEAD is not a route of the old server: %d", code)
	}
	out := "/assets/" + outside.Asset.String()
	for _, c := range []struct {
		path string
		want int
	}{
		{out + "/thumbnail", 404}, {out + "/original", 404}, {out + "/web-video", 404}, {out + "/web-audio", 404},
		{"/assets/nope/thumbnail", 404}, {"/assets/nope/original", 404},
		{"/assets/" + id.Nth(777).String() + "/thumbnail", 404},
		{a + "/web-video", 400}, {a + "/web-audio", 400}, {a + "/web-video?variant=original", 400},
		{"/assets/" + photoB.Asset.String() + "/thumbnail?size=large", 404}, {a + "/thumbnail?size=huge", 400},
		{out + "/web-version", 404}, {"/assets/nope/web-version", 404},
	} {
		if code, _, _ := call("GET", pub+c.path, "", nil, nil); code != c.want {
			t.Errorf("%s = %d, want %d", c.path, code, c.want)
		}
	}

	// The zip: the whole snapshot, a subset in the order asked and as often as asked.
	zipNames := func(code int, b []byte) []string {
		t.Helper()
		if code != 200 {
			t.Fatalf("download = %d %s", code, b)
		}
		zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, f := range zr.File {
			r, _ := f.Open()
			data, _ := io.ReadAll(r)
			_ = r.Close()
			names = append(names, f.Name+"="+string(data[:min(len(data), 4)]))
		}
		return names
	}
	code, header, body = call("POST", pub+"/download", "", nil, map[string]any{"asset_ids": []string{photoB.Asset.String(), outside.Asset.String(), "nope", photoA.Asset.String(), photoB.Asset.String()}})
	names := zipNames(code, body)
	if want := []string{"b.jpg=bbbb", "a.jpg=0123", "b (2).jpg=bbbb"}; !slices.Equal(names, want) {
		t.Errorf("subset zip = %v, want %v", names, want)
	}
	if header.Get("Cache-Control") != "no-store" || header.Get("Content-Type") != "application/zip" ||
		header.Get("Content-Disposition") != `attachment; filename="lumilio-share-20260101-000000.zip"` {
		t.Errorf("zip headers = %v", header)
	}
	code, _, body = call("POST", pub+"/download", "", nil, nil)
	if names := zipNames(code, body); len(names) != 2 {
		t.Errorf("whole zip = %v", names)
	}
	for name, ids := range map[string][]string{"only outside": {outside.Asset.String()}, "only malformed": {"nope"}} {
		if code, _, _ := call("POST", pub+"/download", "", nil, map[string]any{"asset_ids": ids}); code != 404 {
			t.Errorf("download %s = %d, want 404", name, code)
		}
	}

	// A share that does not allow downloads or originals.
	_, view := create("alice", map[string]any{"title": "View", "source_kind": "asset_snapshot", "asset_ids": []string{photoA.Asset.String()}})
	viewPub := "/api/v1/public/shares/" + view["token"].(string)
	for _, c := range []struct{ method, path string }{
		{"GET", viewPub + a + "/original"}, {"POST", viewPub + "/download"}, {"GET", viewPub + "/assets/nope/original"},
		{"GET", viewPub + out + "/original"},
	} {
		if code, _, _ := call(c.method, c.path, "", nil, nil); code != 403 {
			t.Errorf("%s %s = %d, want 403", c.method, c.path, code)
		}
	}
	if code, _, _ := call("GET", viewPub+a+"/thumbnail?size=small", "", nil, nil); code != 200 {
		t.Errorf("thumbnail of a view-only share = %d", code)
	}

	// A share that allows downloads without originals hands out no original:
	// not one by one, not in the zip, whole or a subset. It hands out web
	// versions instead, and an Asset without one is left out, never replaced
	// by its original.
	_, noOriginals := create("alice", map[string]any{"title": "No originals", "source_kind": "asset_snapshot",
		"asset_ids": []string{photoA.Asset.String(), photoB.Asset.String()}, "allow_download": true, "include_originals": false})
	noOriginalsPub := "/api/v1/public/shares/" + noOriginals["token"].(string)
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{"GET", noOriginalsPub + a + "/original", nil},
		{"POST", noOriginalsPub + "/download", map[string]any{"version": "original"}},
		{"POST", noOriginalsPub + "/download", map[string]any{"version": "original", "asset_ids": []string{photoA.Asset.String()}}},
	} {
		if code, _, b := call(c.method, c.path, "", nil, c.body); code != 403 {
			t.Errorf("without originals: %s %s %v = %d %.40q, want 403", c.method, c.path, c.body, code, b)
		}
	}
	if code, h, b := call("GET", noOriginalsPub+a+"/web-version", "", nil, nil); code != 200 || string(b) != largeThumb ||
		h.Get("Content-Type") != "image/webp" || h.Get("Content-Disposition") != "attachment; filename=a.webp" {
		t.Errorf("web version without originals = %d %v %.40q", code, h, b)
	}
	if code, _, b := call("GET", noOriginalsPub+"/assets/"+photoB.Asset.String()+"/web-version", "", nil, nil); code != 404 {
		t.Errorf("a web version not produced = %d %.40q, want 404", code, b)
	}
	for _, body := range []any{nil, map[string]any{"version": "web"}} {
		code, _, b := call("POST", noOriginalsPub+"/download", "", nil, body)
		if names := zipNames(code, b); !slices.Equal(names, []string{"a.webp=RIFF"}) {
			t.Errorf("download of web versions %v = %d %v, want a.webp only", body, code, names)
		}
	}
	if code, _, _ := call("GET", viewPub+a+"/web-version", "", nil, nil); code != 403 {
		t.Errorf("web version of a view-only share = %d, want 403", code)
	}

	// The lifecycle: an active link is not deleted; a revoked one is gone from the public side.
	if code, _, _ := call("DELETE", linkPath, "alice", nil, nil); code != 400 {
		t.Errorf("delete of an active link = %d, want 400", code)
	}
	code, _, b = call("PATCH", linkPath, "alice", nil, map[string]any{"title": "Renamed", "extend_days": 10})
	if got := asJSON(b); code != 200 || got["title"] != "Renamed" || got["token"] != token {
		t.Errorf("patch = %d %v", code, got)
	}
	code, _, b = call("POST", linkPath+"/revoke", "alice", nil, nil)
	if got := asJSON(b); code != 200 || got["status"] != "revoked" || got["revoked_at"] == nil || got["token"] != nil {
		t.Errorf("revoke = %d %v", code, got)
	}
	for _, c := range []struct{ method, path string }{
		{"GET", pub}, {"POST", pub + "/assets/list"}, {"GET", pub + a + "/thumbnail?size=small"}, {"GET", pub + a + "/original"}, {"POST", pub + "/download"},
	} {
		if code, _, b := call(c.method, c.path, "", nil, nil); code != 410 || !strings.Contains(string(b), "share/link-revoked") {
			t.Errorf("revoked: %s %s = %d %s, want 410", c.method, c.path, code, b)
		}
	}
	if code, _, _ := call("DELETE", linkPath, "alice", nil, nil); code != 200 {
		t.Errorf("delete of a revoked link = %d", code)
	}
	if code, _, _ := call("GET", linkPath, "alice", nil, nil); code != 404 {
		t.Errorf("a deleted link = %d", code)
	}
	for _, id := range []string{"not-a-uuid", id.Nth(5).String()} {
		for _, m := range [][2]string{{"GET", ""}, {"PATCH", ""}, {"DELETE", ""}, {"POST", "/revoke"}} {
			var body any
			if m[0] == "PATCH" {
				body = map[string]any{"title": "x"}
			}
			if code, _, _ := call(m[0], "/api/v1/share-links/"+id+m[1], "alice", nil, body); code != 404 {
				t.Errorf("%s %s%s = %d, want 404", m[0], id, m[1], code)
			}
		}
	}

	// A trashed Asset leaves the list and its files, and stays in the snapshot.
	_, again := create("alice", map[string]any{"title": "Again", "source_kind": "asset_snapshot", "asset_ids": []string{photoB.Asset.String()},
		"allow_download": true, "include_originals": true})
	againPub := "/api/v1/public/shares/" + again["token"].(string)
	if _, err := catalog.Transact(cat.Writer, wait.WriteForeground.Start(clk), bind(assetstoretest.Trash, photoB)); err != nil {
		t.Fatal(err)
	}
	if code, _, b := call("POST", againPub+"/assets/list", "", nil, nil); code != 200 || asJSON(b)["total"] != float64(0) {
		t.Errorf("list after trash = %d %s", code, b)
	}
	if code, _, _ := call("GET", againPub+"/assets/"+photoB.Asset.String()+"/original", "", nil, nil); code != 500 {
		t.Errorf("original of a trashed Asset = %d, want the old server's 500", code)
	}
	if code, _, _ := call("POST", againPub+"/download", "", nil, nil); code != 404 {
		t.Errorf("download of a trashed Asset = %d, want 404", code)
	}
	if code, _, _ := call("GET", againPub, "", nil, nil); code != 200 {
		t.Errorf("metadata after trash = %d", code)
	}

	// Who shared it is their display name once they set one, never the name they
	// sign in with.
	if _, ok := meta["owner_name"]; ok {
		t.Errorf("metadata shows the username: %v", meta)
	}
	if _, err := catalog.Transact(cat.Writer, wait.WriteForeground.Start(clk), authstore.Users{}.UpdateDisplayName(alice.ID, "Alice Liddell")); err != nil {
		t.Fatal(err)
	}
	if _, _, b := call("GET", againPub, "", nil, nil); asJSON(b)["owner_name"] != "Alice Liddell" {
		t.Errorf("metadata = %s, want the sharer's name", b)
	}

	// A password: every public route asks for it, and the token it is exchanged
	// for opens them all, for this link and for a day.
	_, locked := create("alice", map[string]any{"title": "Locked", "source_kind": "asset_snapshot", "asset_ids": []string{photoA.Asset.String()}, "password": "open sesame",
		"allow_download": true, "include_originals": true})
	if locked["password_set"] != true {
		t.Errorf("a link with a password = %v", locked)
	}
	lockedToken := locked["token"].(string)
	open := func(tok string) []int {
		t.Helper()
		var codes []int
		p := "/api/v1/public/shares/" + tok
		for _, c := range []struct{ method, path string }{
			{"GET", p}, {"POST", p + "/assets/list"}, {"GET", p + a + "/thumbnail?size=small"}, {"GET", p + a + "/original"}, {"GET", p + a + "/web-version"}, {"POST", p + "/download"},
			{"GET", p + a + "/web-video"}, {"GET", p + a + "/web-audio"},
		} {
			code, _, _ := call(c.method, c.path, "", nil, nil)
			codes = append(codes, code)
		}
		return codes
	}
	all := func(code int) []int { return slices.Repeat([]int{code}, 8) }
	if got := open(lockedToken); !slices.Equal(got, all(401)) {
		t.Errorf("without its password = %v", got)
	}
	unlock := func(tok, password string) (int, map[string]any) {
		t.Helper()
		code, _, b := call("POST", "/api/v1/public/shares/"+tok+"/unlock", "", nil, map[string]any{"password": password})
		return code, asJSON(b)
	}
	if code, m := unlock(lockedToken, "guess"); code != 401 || !strings.HasSuffix(m["type"].(string), "share/password-incorrect") {
		t.Errorf("a wrong password = %d %v", code, m)
	}
	code, m := unlock(lockedToken, "open sesame")
	if code != 200 {
		t.Fatalf("unlock = %d %v", code, m)
	}
	opened := m["token"].(string)
	if got := open(opened); !slices.Equal(got, append(all(200)[:6], 400, 400)) { // a photo has no web video or audio
		t.Errorf("unlocked = %v", got)
	}
	// Its proof opens no other link, and a changed one opens nothing.
	_, other := create("alice", map[string]any{"title": "Other", "source_kind": "asset_snapshot", "asset_ids": []string{photoA.Asset.String()}, "password": "open sesame"})
	_, proof, _ := strings.Cut(opened, ".")
	for _, tok := range []string{other["token"].(string) + "." + proof, opened[:len(opened)-4] + "AAAA", lockedToken + ".", lockedToken + ".AAAAAAAAAAA."} {
		if got := open(tok); !slices.Equal(got, all(401)) {
			t.Errorf("%s = %v", tok, got)
		}
	}
	// The guesses are counted for each link, and a success forgets them.
	for i, want := range []int{401, 401, 401, 429} {
		if code, _ := unlock(lockedToken, "guess"); code != want {
			t.Errorf("guess %d = %d, want %d", i+1, code, want)
		}
	}
	if code, _ := unlock(other["token"].(string), "open sesame"); code != 200 {
		t.Errorf("another link is limited too: %d", code)
	}
	if code, m := unlock(again["token"].(string), ""); code != 200 || m["token"] != again["token"] {
		t.Errorf("unlock of a link without a password = %d %v", code, m)
	}
	clk.Advance(24 * time.Hour)
	if got := open(opened); !slices.Equal(got, all(401)) {
		t.Errorf("a day later = %v", got)
	}

	// An expired link says so, whether or not it has a password, and its owner
	// reads no address until it is extended.
	clk.Advance(30 * 24 * time.Hour)
	for _, tok := range []string{lockedToken, opened, again["token"].(string)} {
		if code, _, b := call("GET", "/api/v1/public/shares/"+tok, "", nil, nil); code != 410 || !strings.Contains(string(b), "share/link-expired") {
			t.Errorf("expired = %d %s", code, b)
		}
	}
	lockedPath := "/api/v1/share-links/" + locked["share_id"].(string)
	if _, _, b := call("GET", lockedPath, "alice", nil, nil); asJSON(b)["token"] != nil {
		t.Errorf("an expired link = %s, want no token", b)
	}
	if _, _, b := call("PATCH", lockedPath, "alice", nil, map[string]any{"extend_days": 1}); asJSON(b)["token"] != lockedToken {
		t.Errorf("an extended link = %s, want its token again", b)
	}
}
