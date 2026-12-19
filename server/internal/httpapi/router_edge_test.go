package httpapi

import (
	"bytes"
	"log/slog"
	"strconv"
	"strings"
	"testing"
)

func readyWorld() *world {
	w := newWorld()
	w.ready = true
	return w
}

var asUser = hdr("Authorization", "Bearer user")

// gin answers a path that differs from a route only by its trailing slash
// with a redirect, before every middleware (gin.go:726-729, :781-795).
func TestTrailingSlashRedirects(t *testing.T) {
	ops := byKeyOf(t)
	var logs bytes.Buffer
	cfg := baseConfig(readyWorld(), stub(ops["GET /api/v1/albums"], nil), stub(ops["POST /api/v1/albums"], nil))
	cfg.Log = slog.New(slog.NewTextHandler(&logs, nil))
	h := mustBind(t, cfg)
	logs.Reset()

	for _, c := range []struct {
		method, path string
		code         int
		location     string
	}{
		{"GET", "/api/v1/albums/", 301, "/api/v1/albums"},
		{"GET", "/api/v1/albums/?sort=new&x=%E5%A4%8F", 301, "/api/v1/albums?sort=new&x=%E5%A4%8F"},
		{"POST", "/api/v1/albums/", 307, "/api/v1/albums"},
		{"GET", "/api/docs/", 301, "/api/docs"},
	} {
		rec := do(h, c.method, c.path, hdr("Origin", "https://app.example.com"), "")
		if rec.Code != c.code || rec.Header().Get("Location") != c.location {
			t.Errorf("%s %s: %d %v", c.method, c.path, rec.Code, rec.Header())
		}
		for k := range rec.Header() {
			if strings.HasPrefix(k, "Access-Control") || k == "Vary" {
				t.Errorf("%s %s: the redirect carries %s", c.method, c.path, k)
			}
		}
	}
	if logs.Len() != 0 {
		t.Errorf("a redirect is not logged: %s", logs.String())
	}
	// The origin policy does not run: a bad origin is still redirected.
	if rec := do(h, "GET", "/api/v1/albums/", hdr("Origin", "null"), ""); rec.Code != 301 {
		t.Errorf("origin policy ran before the redirect: %d", rec.Code)
	}
	// A route that is not there with or without the slash, "/" itself, and a
	// method with no such route are not redirected.
	for _, c := range [][2]string{{"GET", "/api/v1/nope/"}, {"GET", "/"}, {"DELETE", "/api/v1/albums/"}} {
		if rec := do(h, c[0], c[1], nil, ""); rec.Code == 301 || rec.Code == 307 {
			t.Errorf("%s %s: %d", c[0], c[1], rec.Code)
		}
	}
	// X-Forwarded-Prefix is sanitized and put before the path.
	rec := do(h, "GET", "/api/v1/albums/", hdr("X-Forwarded-Prefix", "/proxy//a b/"), "")
	if rec.Code != 301 || rec.Header().Get("Location") != "/proxy/ab/api/v1/albums" {
		t.Errorf("%d %v", rec.Code, rec.Header())
	}
}

type albumAssetsInput struct {
	ID int64 `path:"id"`
}

type shareInput struct {
	Token string `path:"token"`
}

// gin with UseRawPath off matches the decoded path (gin.go:692-701).
func TestEncodedSlashIsASeparator(t *testing.T) {
	ops := byKeyOf(t)
	var id string
	album := ops["GET /api/v1/albums/{id}/assets"]
	h := mustBind(t, baseConfig(readyWorld(), func(api *API) {
		Register(api, Operation{Method: album.Method, Path: album.Path, Access: Read, Status: 204},
			func(_ *Call, in *albumAssetsInput) (*none, error) { id = strconv.FormatInt(in.ID, 10); return nil, nil })
	}))
	if rec := do(h, "GET", "/api/v1/albums/7%2Fassets", asUser, ""); rec.Code != 204 || id != "7" {
		t.Fatalf("%d %q", rec.Code, id)
	}
	sh := ops["GET /api/v1/public/shares/{token}"]
	share := mustBind(t, baseConfig(readyWorld(), func(api *API) {
		Register(api, Operation{Method: sh.Method, Path: sh.Path, Access: Write, Status: 204},
			func(_ *Call, in *shareInput) (*none, error) { id = in.Token; return nil, nil })
	}))
	if rec := do(share, "GET", "/api/v1/public/shares/a%20b", nil, ""); rec.Code != 204 || id != "a b" {
		t.Fatalf("%d %q", rec.Code, id)
	}
}

// gin matches an empty parameter in a middle segment, never a last one
// (tree.go:491-495, 525-529); huma then refuses it (huma.go:988-991), after
// the gates.
func TestEmptyMiddleParameter(t *testing.T) {
	ops := byKeyOf(t)
	called := false
	album := ops["GET /api/v1/albums/{id}/assets"]
	h := mustBind(t, baseConfig(readyWorld(), func(api *API) {
		Register(api, Operation{Method: album.Method, Path: album.Path, Access: Read, Status: 204},
			func(*Call, *albumAssetsInput) (*none, error) { called = true; return nil, nil })
	}))
	rec := do(h, "GET", "/api/v1/albums//assets", asUser, "")
	if p := problemOf(t, rec); rec.Code != 400 || p["type"] != "about:blank" || len(p) != 3 || called {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	// The gate comes first.
	if rec := do(h, "GET", "/api/v1/albums//assets", nil, ""); rec.Code != 401 {
		t.Fatalf("anonymous: %d", rec.Code)
	}
	// A trailing empty segment is no route; its twin is, so it is redirected.
	if rec := do(h, "GET", "/api/v1/albums/x/assets/", asUser, ""); rec.Code != 301 {
		t.Fatalf("trailing: %d", rec.Code)
	}
	if rec := do(h, "GET", "/api/v1/albums/", asUser, ""); rec.Code == 400 || rec.Code == 204 {
		t.Fatalf("an empty last parameter matched: %d", rec.Code)
	}
	if rec := do(h, "GET", "/api/v1/albums/7/assets", asUser, ""); rec.Code != 204 || !called {
		t.Fatalf("%d", rec.Code)
	}
}
