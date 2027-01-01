package app

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/auth"
	authcompose "lumilio.dev/server/internal/auth/compose"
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
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/repofs/repofstest"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

func TestMediaIsWiredAtItsBatchAndRegistersNoSchema(t *testing.T) {
	found := false
	for _, w := range sortedWirings() {
		if w.Unit == "media" {
			found = w.Batch == 24
		}
	}
	if !found {
		t.Error("media is not wired at batch 24")
	}
	for _, e := range schemaTable {
		if e.name == "media" {
			t.Error("media has no table, so no schema")
		}
	}
}

// The wiring needs the auth service of an earlier wiring, for the media token.
func TestMediaWiringNeedsTheAuthService(t *testing.T) {
	if err := wireMedia(&Gen{Coordinator: access.New(clock.NewFake(time.Time{}))}); err == nil {
		t.Error("media was wired with no auth service")
	}
}

// Amendment 483: the wiring registers the ten operations through huma, and
// adds no loop, step or source.
func TestMediaWiringRegistersItsOperations(t *testing.T) {
	g := &Gen{Coordinator: access.New(clock.NewFake(time.Time{}))}
	if err := Provide(g, &authops.Service{}); err != nil {
		t.Fatal(err)
	}
	if err := wireMedia(g); err != nil {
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
		"GET " + base + "/thumbnail-sheet", "GET " + base + "/{id}/audio/web", "GET " + base + "/{id}/export", "GET " + base + "/{id}/original",
		"GET " + base + "/{id}/thumbnail", "GET " + base + "/{id}/video/web",
		"HEAD " + base + "/{id}/audio/web", "HEAD " + base + "/{id}/original", "HEAD " + base + "/{id}/thumbnail", "HEAD " + base + "/{id}/video/web",
		"POST " + base + "/download",
	}
	if !slices.Equal(got, want) {
		t.Errorf("operations = %v, want %v", got, want)
	}
	if len(g.loops) != 0 || len(g.steps) != 0 || len(g.sources) != 0 {
		t.Errorf("the unit adds no loop, step or source: %v %v %v", g.loops, g.steps, g.sources)
	}
}

// The configuration the wiring hands the read operations is the generation's:
// the Stamper of its own Coordinator, without which every handle on an Asset's
// place carries the zero Cutover and is refused busy once the Repository has a
// committed barrier, and another Coordinator's sequence would be refused or
// admitted regardless of this generation's commits (DESIGN 11, amendment 530).
func TestMediaWiringPassesTheGenerationsValuesThrough(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	coord := access.New(clk)
	g := &Gen{Clock: clk, Coordinator: coord}
	cfg := mediaConfig(g, &authops.Service{})
	if cfg.Stamper == (access.Stamper{}) || cfg.Stamper != coord.Stamper() || cfg.Stamper == access.New(clk).Stamper() {
		t.Error("the stamper is not the generation's coordinator's")
	}
	if cfg.Clock != g.Clock || cfg.Catalog == nil || cfg.MediaToken == nil {
		t.Error("the clock, the catalog or the media token check is not the generation's")
	}
}

func serveWith(h http.Handler, method, path, as string, header map[string]string, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if as != "" {
		req.Header.Set("Authorization", "Bearer "+as)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// The routes over the generation's catalog and a real Repository: the bytes,
// the headers and the status codes of the recorded scenarios
// (browse-media-original-thumbnail, auth-media-token, browse-media-web,
// export-formats-options), the access order and the media token.
func TestMediaWiringServesAnAssetsBytes(t *testing.T) {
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
	if !auth.IsAdminRole(string(administrator.Role)) {
		t.Fatalf("the first user is %q, not an administrator", administrator.Role)
	}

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
	original := strings.Repeat("0123456789", 100)
	photo := insert(alice.ID, "trip/photo.jpg", asset.Photo, original)
	clip := insert(alice.ID, "trip/clip.mp4", asset.Video, "clip bytes")
	thumb := "RIFFxxxxWEBPthumbnail"
	if _, err := catalog.Transact(cat.Writer, wait.WriteForeground.Start(clk), pipelinestore.Thumbnails{}.Write(pipelinestore.Thumbnail{
		Asset: photo.Asset, Size: pipeline.Small, Fence: photo.Content, Version: pipeline.Version, Name: "small.webp",
		MimeType: "image/webp", Repository: fix.Repo.ID,
	})); err != nil {
		t.Fatal(err)
	}
	small, err := repofsArtifact(photo.Content, "derivatives", "small.webp")
	if err != nil {
		t.Fatal(err)
	}
	fix.Write(t, small, thumb, 0o644)

	g := &Gen{Clock: clk, IDs: &id.Sequence{}, Catalog: cat, Foreground: cat.Writer, Background: cat.Writer.Background(),
		Coordinator: access.New(clk), Reads: fix.Reads}
	authSvc, err := authops.New(authops.Config{
		Catalog: authops.NewCatalog(cat.Reader, cat.Writer), Clock: clk, Secret: "0123456789abcdef0123456789abcdef",
		Auth: config.AuthConfig{
			AccessTokenTTL: 15 * time.Minute, RefreshTokenTTL: time.Hour, MediaTokenTTL: 10 * time.Minute,
			RateLimit: config.AuthRateLimitConfig{IPAttempts: 3, SubjectAttempts: 2, Window: time.Minute, Lockout: 5 * time.Minute, MaxEntries: 8},
		},
		Origin: auth.OriginConfig{Normalize: config.NormalizeOrigin},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := Provide(g, authSvc); err != nil {
		t.Fatal(err)
	}
	if err := wireMedia(g); err != nil {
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
	token := func(u auth.User) string {
		tok, _, err := authSvc.MediaToken(wait.ReadSnapshot.Start(clk), u.ID)
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	path := "/api/v1/assets/" + photo.Asset.String()

	// The original: bytes, validators, ranges.
	rec := serveWith(h, "GET", path+"/original", "alice", nil, "")
	if rec.Code != 200 || rec.Body.String() != original {
		t.Fatalf("original = %d, %d bytes", rec.Code, rec.Body.Len())
	}
	for name, want := range map[string]string{
		"Cache-Control": "private, max-age=86400", "Content-Type": "image/jpeg", "Content-Length": "1000",
		"Content-Disposition": `inline; filename="photo.jpg"`, "Accept-Ranges": "bytes",
	} {
		if got := rec.Header().Get(name); got != want {
			t.Errorf("original %s = %q, want %q", name, got, want)
		}
	}
	if rec := serveWith(h, "GET", path+"/original", "alice", map[string]string{"Range": "bytes=-50"}, ""); rec.Code != 206 ||
		rec.Header().Get("Content-Range") != "bytes 950-999/1000" || rec.Body.String() != original[950:] ||
		rec.Header().Get("Cache-Control") != "private, max-age=86400" {
		t.Errorf("range = %d %q %q %q", rec.Code, rec.Header().Get("Content-Range"), rec.Body, rec.Header().Get("Cache-Control"))
	}
	// An owner-checked answer is private to caches, its 304 too (amendment 571 (c)).
	if rec := serveWith(h, "GET", path+"/original", "alice", map[string]string{"If-Modified-Since": "Fri, 01 Jan 2100 00:00:00 GMT"}, ""); rec.Code != 304 ||
		rec.Body.Len() != 0 || rec.Header().Get("Cache-Control") != "private, max-age=86400" {
		t.Errorf("conditional original = %d %v", rec.Code, rec.Header())
	}
	if rec := serveWith(h, "HEAD", path+"/original", "alice", nil, ""); rec.Code != 200 || rec.Body.Len() != 0 || rec.Header().Get("Content-Length") != "1000" {
		t.Errorf("HEAD = %d %d %q", rec.Code, rec.Body.Len(), rec.Header().Get("Content-Length"))
	}
	if rec := serveWith(h, "GET", path+"/original", "admin", nil, ""); rec.Code != 200 {
		t.Errorf("administrator = %d", rec.Code)
	}

	// Who may read it: the media token stands in for a session. Another user's
	// Asset answers 404, as an unknown one, so its existence is not disclosed.
	for _, c := range []struct {
		name, query, as string
		want            int
	}{
		{"no credentials", "", "", 401},
		{"another user", "", "bob", 404},
		{"owner's token", "?mt=" + token(alice), "", 200},
		{"admin's token", "?mt=" + token(administrator), "", 200},
		{"other user's token", "?mt=" + token(bob), "", 404},
		{"junk token", "?mt=junk", "", 401},
		{"blank token", "?mt=%20", "", 401},
		{"access token as media token", "?mt=alice", "", 401},
	} {
		if rec := serveWith(h, "GET", path+"/original"+c.query, c.as, nil, ""); rec.Code != c.want {
			t.Errorf("%s: %d, want %d", c.name, rec.Code, c.want)
		}
	}
	// The admin right is the user row's role at the check, not the one signed
	// into the token (amendment 567, which departs from legacy
	// assetmedia.go:146): a role change, which does not advance auth_version,
	// holds on a live token at once.
	authCat := authops.NewCatalog(cat.Reader, cat.Writer)
	edit := func(target auth.UserID, e auth.UserEdit) {
		t.Helper()
		if _, err := authCat.AdminUpdate(wait.WriteForeground.Start(clk), administrator.ID, target, e, authcompose.AvatarEdit{}); err != nil {
			t.Fatalf("admin update of %d: %v", target, err)
		}
	}
	role := func(r auth.Role) auth.UserEdit { return auth.UserEdit{Role: &r} }
	active := func(b bool) auth.UserEdit { return auth.UserEdit{IsActive: &b} }
	carol, dave, erin := reg("carol"), reg("dave"), reg("erin")
	edit(carol.ID, role(auth.RoleAdmin))
	carolToken := token(auth.User{ID: carol.ID}) // minted while carol is an administrator
	edit(carol.ID, role(auth.RoleUser))
	if rec := serveWith(h, "GET", path+"/original?mt="+carolToken, "", nil, ""); rec.Code != 404 {
		t.Errorf("a token minted as admin, demoted since = %d, want 404", rec.Code)
	}
	daveToken := token(auth.User{ID: dave.ID}) // minted while dave is a user
	edit(dave.ID, role(auth.RoleAdmin))
	if rec := serveWith(h, "GET", path+"/original?mt="+daveToken, "", nil, ""); rec.Code != 200 {
		t.Errorf("a token minted as user, promoted since = %d, want 200", rec.Code)
	}
	erinToken := token(auth.User{ID: erin.ID})
	edit(erin.ID, active(false))
	if rec := serveWith(h, "GET", path+"/original?mt="+erinToken, "", nil, ""); rec.Code != 401 {
		t.Errorf("a token of a deactivated user = %d, want 401", rec.Code)
	}
	if rec := serveWith(h, "GET", path+"/thumbnail?size=small&mt="+token(alice), "", nil, ""); rec.Code != 200 ||
		rec.Header().Get("Cache-Control") != "private, max-age=86400, must-revalidate" {
		t.Errorf("thumbnail with a token = %d %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
	if rec := serveWith(h, "GET", path+"/original?mt="+token(alice), "", nil, ""); rec.Code != 200 || rec.Header().Get("Cache-Control") != "private, max-age=86400" {
		t.Errorf("original with a token = %d %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
	missing := "/api/v1/assets/" + id.Nth(777).String()
	for _, c := range []struct {
		path string
		want int
	}{{missing + "/original", 404}, {missing + "/thumbnail", 404}, {missing + "/video/web", 404}, {"/api/v1/assets/nope/original", 400}} {
		if rec := serveWith(h, "GET", c.path, "alice", nil, ""); rec.Code != c.want {
			t.Errorf("%s = %d, want %d", c.path, rec.Code, c.want)
		}
		if rec := serveWith(h, "GET", c.path, "", nil, ""); rec.Code != c.want {
			t.Errorf("anonymous %s = %d, want %d", c.path, rec.Code, c.want)
		}
	}

	// The thumbnail: its ETag, and a 304 for it.
	rec = serveWith(h, "GET", path+"/thumbnail?size=small", "alice", nil, "")
	etag := rec.Header().Get("ETag")
	if rec.Code != 200 || rec.Body.String() != thumb || etag == "" || rec.Header().Get("Content-Type") != "image/webp" ||
		rec.Header().Get("Cache-Control") != "private, max-age=86400, must-revalidate" || rec.Header().Get("Vary") != "Accept-Encoding" {
		t.Fatalf("thumbnail = %d %v", rec.Code, rec.Header())
	}
	if rec := serveWith(h, "GET", path+"/thumbnail?size=small", "alice", map[string]string{"If-None-Match": etag}, ""); rec.Code != 304 || rec.Header().Get("Etag") != etag ||
		rec.Header().Get("Cache-Control") != "private, max-age=86400, must-revalidate" {
		t.Errorf("conditional thumbnail = %d %v", rec.Code, rec.Header())
	}
	if rec := serveWith(h, "GET", path+"/thumbnail?size=small", "alice", map[string]string{"Range": "bytes=0-1"}, ""); rec.Code != 206 ||
		rec.Header().Get("Cache-Control") != "private, max-age=86400, must-revalidate" {
		t.Errorf("thumbnail range = %d %v", rec.Code, rec.Header())
	}
	for _, c := range []struct {
		query string
		want  int
	}{{"?size=large", 404}, {"?size=waveform", 404}, {"", 404}, {"?size=huge", 400}} {
		if rec := serveWith(h, "GET", path+"/thumbnail"+c.query, "alice", nil, ""); rec.Code != c.want {
			t.Errorf("thumbnail%s = %d, want %d", c.query, rec.Code, c.want)
		}
	}

	// A video: the unpinned URL redirects to the original until a web version is published.
	clipPath := "/api/v1/assets/" + clip.Asset.String() + "/video/web"
	rec = serveWith(h, "GET", clipPath+"?mt=tok", "alice", nil, "")
	if rec.Code != 307 || rec.Header().Get("Location") != "web?mt=tok&variant=original" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("redirect = %d %v", rec.Code, rec.Header())
	}
	if rec := serveWith(h, "GET", clipPath+"?variant=web", "alice", nil, ""); rec.Code != 404 {
		t.Errorf("web before = %d", rec.Code)
	}
	webPath, err := repofsArtifact(clip.Content, "transcode", "web.mp4")
	if err != nil {
		t.Fatal(err)
	}
	fix.Write(t, webPath, "web mp4 bytes", 0o644)
	if rec := serveWith(h, "GET", clipPath, "alice", nil, ""); rec.Code != 307 || rec.Header().Get("Location") != "web?variant=web" {
		t.Errorf("redirect after = %d %v", rec.Code, rec.Header())
	}
	if rec := serveWith(h, "GET", clipPath+"?variant=web", "alice", nil, ""); rec.Code != 200 || rec.Body.String() != "web mp4 bytes" ||
		rec.Header().Get("Content-Type") != "video/mp4" || rec.Header().Get("Accept-Ranges") != "bytes" || rec.Header().Get("Cache-Control") != "private, max-age=86400" {
		t.Errorf("web = %d %v", rec.Code, rec.Header())
	}
	if rec := serveWith(h, "GET", clipPath+"?variant=web", "alice", map[string]string{"Range": "bytes=0-2"}, ""); rec.Code != 206 || rec.Body.String() != "web" ||
		rec.Header().Get("Cache-Control") != "private, max-age=86400" {
		t.Errorf("web range = %d %v", rec.Code, rec.Header())
	}
	if rec := serveWith(h, "GET", clipPath+"?variant=original", "alice", nil, ""); rec.Code != 200 || rec.Body.String() != "clip bytes" || rec.Header().Get("Content-Type") != "video/mp4" ||
		rec.Header().Get("Cache-Control") != "private, max-age=86400" {
		t.Errorf("original variant = %d %v", rec.Code, rec.Header())
	}
	for _, p := range []string{path + "/video/web", "/api/v1/assets/" + clip.Asset.String() + "/audio/web"} {
		if rec := serveWith(h, "GET", p, "alice", nil, ""); rec.Code != 400 {
			t.Errorf("%s = %d", p, rec.Code)
		}
	}

	// The export and the archive.
	if rec := serveWith(h, "GET", path+"/export?format=gif", "alice", nil, ""); rec.Code != 400 {
		t.Errorf("export gif = %d", rec.Code)
	}
	if rec := serveWith(h, "GET", path+"/export?format=png", "alice", nil, ""); rec.Code != 422 {
		t.Errorf("export of bytes that are no image = %d", rec.Code)
	}
	if rec := serveWith(h, "GET", path+"/export?format=png", "bob", nil, ""); rec.Code != 404 {
		t.Errorf("export as another user = %d", rec.Code)
	}
	body := `{"asset_ids":["` + photo.Asset.String() + `","` + clip.Asset.String() + `"]}`
	rec = serveWith(h, "POST", "/api/v1/assets/download", "alice", nil, body)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/zip" || rec.Header().Get("Cache-Control") != "no-store" ||
		!strings.HasPrefix(rec.Header().Get("Content-Disposition"), `attachment; filename="lumilio-assets-`) {
		t.Fatalf("download = %d %v", rec.Code, rec.Header())
	}
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil || len(zr.File) != 2 || zr.File[0].Name != "photo.jpg" || zr.File[1].Name != "clip.mp4" {
		t.Fatalf("archive = %v %v", zr, err)
	}
	f, _ := zr.File[1].Open()
	if b, _ := io.ReadAll(f); string(b) != "clip bytes" {
		t.Errorf("entry = %q", b)
	}
	for _, c := range []struct {
		as, body string
		want     int
	}{
		{"alice", `{"asset_ids":[]}`, 400}, {"alice", `{"asset_ids":["nope"]}`, 400}, {"bob", body, 404},
		{"", body, 401}, {"alice", `{"asset_ids":["` + id.Nth(777).String() + `"]}`, 404},
	} {
		if rec := serveWith(h, "POST", "/api/v1/assets/download", c.as, nil, c.body); rec.Code != c.want {
			t.Errorf("download %s as %q = %d, want %d", c.body, c.as, rec.Code, c.want)
		}
	}
	if rec := serveWith(h, "POST", "/api/v1/assets/download?mt="+token(alice), "", nil, body); rec.Code != 200 {
		t.Errorf("download with a token = %d", rec.Code)
	}
}

// repofsArtifact is the tree path of an artifact of the current pipeline version.
func repofsArtifact(content id.ID, stage, name string) (string, error) {
	p, err := repofs.ArtifactPath(repofs.ArtifactID{SourceFence: content.String(), Stage: stage, PipelineVersion: pipeline.Version, Name: name})
	return p.String(), err
}

// bind is a transaction of a store function that takes the transaction and one
// value (the fixture seam of asset-core): the wiring's test names no
// transaction and writes no body (rule tx-capability).
func bind[Tx, V, R any](f func(Tx, V) (R, error), v V) func(Tx) (R, error) {
	return func(tx Tx) (R, error) { return f(tx, v) }
}
