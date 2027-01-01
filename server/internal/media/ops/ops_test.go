package ops_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/auth"
	authops "lumilio.dev/server/internal/auth/ops"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/media"
	"lumilio.dev/server/internal/media/ops"
	"lumilio.dev/server/internal/media/store"
	"lumilio.dev/server/internal/native/vips"
	"lumilio.dev/server/internal/pipeline"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

var photoBytes = []byte(strings.Repeat("0123456789abcdef", 64)) // 1024 bytes

// The access decision before any file: the order of the old authorizedAsset
// (a missing Asset is 404 before nobody is 401, and a stranger is 403), for a
// session and for a media token, and the scope every read is made in.
func TestAccessCells(t *testing.T) {
	w := newWorld(t)
	aid := w.add(alice, asset.Photo, "a.jpg", "image/jpeg", "a.jpg", photoBytes)
	w.tokens["alice-token"] = authops.MediaClaims{User: alice, Role: auth.RoleUser}
	w.tokens["bob-token"] = authops.MediaClaims{User: bob, Role: auth.RoleUser}
	w.tokens["admin-token"] = authops.MediaClaims{User: admin, Role: auth.RoleAdmin}
	// The admin right is the claims' role, which auth/ops.CheckMediaToken takes
	// from the user row at the check (amendment 567); this fake answers claims
	// directly: a user id nobody else holds, claimed admin, reads.
	w.tokens["promoted-token"] = authops.MediaClaims{User: bob, Role: "Admin"}
	missing := id.Nth(9999)
	for _, c := range []struct {
		name  string
		req   ops.Request
		asset id.ID
		want  problem.Code
		check string
	}{
		{"owner", session(alice), aid, "", ""},
		{"administrator", administrator(), aid, "", ""},
		{"other user", session(bob), aid, problem.OutOfScope, ""},
		{"nobody", ops.Request{}, aid, problem.AboutUnauthorized, ""},
		{"nobody with a blank token", ops.Request{Token: "  "}, aid, problem.AboutUnauthorized, ""},
		{"unknown asset, nobody", ops.Request{}, missing, problem.AboutNotFound, ""},
		{"unknown asset, other user", session(bob), missing, problem.AboutNotFound, ""},
		{"owner's token", ops.Request{Token: " alice-token "}, aid, "", "alice-token"},
		{"admin's token", ops.Request{Token: "admin-token"}, aid, "", "admin-token"},
		{"other user's token", ops.Request{Token: "bob-token"}, aid, problem.OutOfScope, "bob-token"},
		{"token claiming admin for another user's original", ops.Request{Token: "promoted-token"}, aid, "", "promoted-token"},
		{"junk token", ops.Request{Token: "junk"}, aid, problem.AboutUnauthorized, "junk"},
		{"a session beats a token", ops.Request{Caller: asset.Caller{Signed: true, User: bob}, Token: "alice-token"}, aid, problem.OutOfScope, ""},
	} {
		w.checked, w.cat.scopes = nil, nil
		_, err := w.reads.Original(nil, dl, c.req, c.asset)
		if got := refusal(t, err); got != c.want {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
		if (c.check == "") != (len(w.checked) == 0) || len(w.checked) > 0 && w.checked[0] != c.check {
			t.Errorf("%s: tokens checked = %q, want %q", c.name, w.checked, c.check)
		}
		if c.want == "" {
			if len(w.cat.scopes) != 1 || w.cat.scopes[0] != owner.Of(alice) {
				t.Errorf("%s: read in %v, want the Asset's owner", c.name, w.cat.scopes)
			}
		} else if len(w.cat.scopes) != 0 {
			t.Errorf("%s: the Asset was read after the refusal", c.name)
		}
	}
}

func TestATokenWithNoCheckIsRefused(t *testing.T) {
	w := newWorld(t)
	aid := w.add(alice, asset.Photo, "a.jpg", "image/jpeg", "a.jpg", photoBytes)
	reads := ops.NewReads(ops.ReadsConfig{Catalog: w.cat, Clock: clock.NewFake(epoch)})
	_, err := reads.Original(nil, dl, ops.Request{Token: "t"}, aid)
	if got := refusal(t, err); got != problem.AboutUnauthorized {
		t.Errorf("refusal = %q", got)
	}
}

// Any failure of the check is 401: no check at all, a refusal, an error.
func TestAnyFailureOfTheTokenCheckIs401(t *testing.T) {
	aidOf := func(w *world) id.ID { return w.add(alice, asset.Photo, "a.jpg", "image/jpeg", "a.jpg", photoBytes) }
	t.Run("no check", func(t *testing.T) {
		w := newWorld(t)
		aid := aidOf(w)
		reads := ops.NewReads(ops.ReadsConfig{Catalog: w.cat, Clock: clock.NewFake(epoch)})
		_, err := reads.Original(nil, dl, ops.Request{Token: "x"}, aid)
		if got := refusal(t, err); got != problem.AboutUnauthorized {
			t.Errorf("refusal = %q", got)
		}
	})
	for name, failure := range map[string]error{
		"refused":         auth.ErrInvalidToken,
		"erroring":        errors.New("catalog is down"),
		"expired":         errors.New("token is expired"),
		"wrapped refusal": fmt.Errorf("error parsing media token: %w", auth.ErrInvalidToken),
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			aid := aidOf(w)
			w.tokens["x"] = authops.MediaClaims{User: alice, Role: auth.RoleUser} // a good token, but the check fails
			w.tokenErr = failure
			_, err := w.reads.Original(nil, dl, ops.Request{Token: "x"}, aid)
			if got := refusal(t, err); got != problem.AboutUnauthorized {
				t.Errorf("refusal = %q", got)
			}
			if len(w.checked) != 1 {
				t.Errorf("the check ran %d times", len(w.checked))
			}
		})
	}
}

// access hands the token check the request's own reader, the one the Asset's
// owner was read on (amendment 474, DESIGN 9.3).
func TestTheTokenCheckGetsTheRequestsReader(t *testing.T) {
	w := newWorld(t)
	aid := w.add(alice, asset.Photo, "a.jpg", "image/jpeg", "a.jpg", photoBytes)
	w.tokens["t"] = authops.MediaClaims{User: alice, Role: auth.RoleUser}
	r := &catalog.Reader{}
	if _, err := w.reads.Original(r, dl, ops.Request{Token: "t"}, aid); err != nil {
		t.Fatal(err)
	}
	if len(w.tokenReaders) != 1 || w.tokenReaders[0] != r {
		t.Errorf("the check got %v, want the request's reader %p", w.tokenReaders, r)
	}
	if len(w.cat.readers) == 0 || w.cat.readers[0] != r {
		t.Errorf("OwnerOf got %v, want %p", w.cat.readers, r)
	}
}

func TestOriginalIsServedAsRecorded(t *testing.T) {
	w := newWorld(t)
	aid := w.add(alice, asset.Photo, "trip/a.jpg", "image/jpeg", `my "a".jpg`, photoBytes)
	st, err := w.reads.Original(nil, dl, session(alice), aid)
	if err != nil {
		t.Fatal(err)
	}
	rec := w.serve(st, "GET", nil)
	if rec.Code != 200 || !bytes.Equal(rec.Body.Bytes(), photoBytes) {
		t.Fatalf("GET = %d, %d bytes", rec.Code, rec.Body.Len())
	}
	for name, want := range map[string]string{
		"Cache-Control":       "private, max-age=86400",
		"Content-Type":        "image/jpeg",
		"Content-Disposition": `inline; filename="my "a".jpg"`,
		"Content-Length":      "1024",
		"Accept-Ranges":       "bytes",
	} {
		if got := rec.Header().Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if rec.Header().Get("Last-Modified") == "" {
		t.Error("no Last-Modified: the validator of DESIGN 9.5")
	}
	if rec.Header().Get("ETag") != "" {
		t.Error("an original has no ETag")
	}
	head := w.serve(st, "HEAD", nil)
	if head.Code != 200 || head.Body.Len() != 0 || head.Header().Get("Content-Length") != "1024" {
		t.Errorf("HEAD = %d %d %q", head.Code, head.Body.Len(), head.Header().Get("Content-Length"))
	}
}

// Range, If-Range and the conditional headers are http.ServeContent's, with the
// file's modification time as the validator (DESIGN 9.5): the cases recorded
// for browse-media-original-thumbnail.
func TestOriginalAnswersRangeAndConditionals(t *testing.T) {
	w := newWorld(t)
	aid := w.add(alice, asset.Photo, "a.jpg", "image/jpeg", "a.jpg", photoBytes)
	st, err := w.reads.Original(nil, dl, session(alice), aid)
	if err != nil {
		t.Fatal(err)
	}
	modified := w.serve(st, "HEAD", nil).Header().Get("Last-Modified")
	for _, c := range []struct {
		name   string
		method string
		header map[string]string
		code   int
		body   string
		rng    string
	}{
		{"first bytes", "GET", map[string]string{"Range": "bytes=0-99"}, 206, string(photoBytes[:100]), "bytes 0-99/1024"},
		{"from an offset", "GET", map[string]string{"Range": "bytes=1000-"}, 206, string(photoBytes[1000:]), "bytes 1000-1023/1024"},
		{"suffix", "GET", map[string]string{"Range": "bytes=-50"}, 206, string(photoBytes[974:]), "bytes 974-1023/1024"},
		{"end clamped", "GET", map[string]string{"Range": "bytes=1000-99999"}, 206, string(photoBytes[1000:]), "bytes 1000-1023/1024"},
		{"past the end", "GET", map[string]string{"Range": "bytes=99999-"}, 416, "invalid range: failed to overlap\n", "bytes */1024"},
		{"malformed", "GET", map[string]string{"Range": "bytes=abc"}, 416, "invalid range\n", ""},
		{"another unit", "GET", map[string]string{"Range": "items=0-9"}, 416, "invalid range\n", ""},
		{"HEAD range", "HEAD", map[string]string{"Range": "bytes=0-9"}, 206, "", "bytes 0-9/1024"},
		{"not modified since a later date", "GET", map[string]string{"If-Modified-Since": "Fri, 01 Jan 2100 00:00:00 GMT"}, 304, "", ""},
		{"modified since the epoch", "GET", map[string]string{"If-Modified-Since": "Thu, 01 Jan 1970 00:00:00 GMT"}, 200, string(photoBytes), ""},
		{"if-none-match is ignored without an ETag", "GET", map[string]string{"If-None-Match": `"anything"`}, 200, string(photoBytes), ""},
		{"if-range date after the file", "GET", map[string]string{"If-Range": "Fri, 01 Jan 2100 00:00:00 GMT", "Range": "bytes=0-9"}, 200, string(photoBytes), ""},
		{"stale if-range date", "GET", map[string]string{"If-Range": "Thu, 01 Jan 1970 00:00:00 GMT", "Range": "bytes=0-9"}, 200, string(photoBytes), ""},
		{"if-range with the validator", "GET", map[string]string{"If-Range": modified, "Range": "bytes=0-9"}, 206, string(photoBytes[:10]), "bytes 0-9/1024"},
	} {
		rec := w.serve(st, c.method, c.header)
		if rec.Code != c.code || rec.Body.String() != c.body || rec.Header().Get("Content-Range") != c.rng {
			t.Errorf("%s: %d %q range %q, want %d %q %q", c.name, rec.Code, rec.Body.String(), rec.Header().Get("Content-Range"), c.code, c.body, c.rng)
		}
		if got := rec.Header().Get("Content-Disposition"); got != `inline; filename="a.jpg"` {
			t.Errorf("%s: Content-Disposition = %q", c.name, got)
		}
		// 200, 206 and 304 keep the private Cache-Control (amendment 571 (c));
		// a 416 is http.ServeContent's error, which clears it.
		if c.code != 416 {
			if got := rec.Header().Get("Cache-Control"); got != "private, max-age=86400" {
				t.Errorf("%s: Cache-Control = %q", c.name, got)
			}
		}
	}
}

// INV-16: an Asset whose original cannot be opened now is refused from the
// catalog alone, before any file is touched.
func TestOriginalOfAnUnavailableAssetIsRefusedFromTheCatalog(t *testing.T) {
	w := newWorld(t)
	for _, c := range []struct {
		name string
		f    func(l *store.Located)
		want problem.Code
	}{
		{"trashed", func(l *store.Located) { l.Lifecycle = asset.LifecycleTrashed; l.Places = nil }, problem.AssetTrashed},
		{"missing", func(l *store.Located) { l.Lifecycle = asset.LifecycleMissing; l.Places = nil }, problem.AssetMissing},
		{"offline", func(l *store.Located) { l.Copies[0].Reach = storage.ReachOffline }, problem.AssetOffline},
	} {
		aid := w.add(alice, asset.Photo, "u-"+c.name+".jpg", "image/jpeg", "u.jpg", photoBytes)
		w.with(aid, c.f)
		if err := os.Remove(filepath.Join(w.fix.Dir, "u-"+c.name+".jpg")); err != nil {
			t.Fatal(err)
		}
		_, err := w.reads.Original(nil, dl, session(alice), aid)
		if got := refusal(t, err); got != c.want {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
}

// A present entry whose file is gone, a Repository that cannot be reached and
// one under maintenance, each as the old OpenAsset answered it.
func TestOriginalThatDoesNotOpen(t *testing.T) {
	w := newWorld(t)
	gone := w.add(alice, asset.Photo, "gone.jpg", "image/jpeg", "gone.jpg", photoBytes)
	if err := os.Remove(filepath.Join(w.fix.Dir, "gone.jpg")); err != nil {
		t.Fatal(err)
	}
	if _, err := w.original(session(alice), gone); refusal(t, err) != problem.AssetMissing {
		t.Errorf("file gone: %v", err)
	}
	noPlace := w.add(alice, asset.Photo, "np.jpg", "image/jpeg", "np.jpg", photoBytes)
	w.with(noPlace, func(l *store.Located) { l.Places = nil })
	if _, err := w.original(session(alice), noPlace); refusal(t, err) != problem.AssetMissing {
		t.Errorf("no present file: %v", err)
	}
	for _, c := range []struct {
		name  string
		reach storage.ReachState
		want  problem.Code
	}{
		{"maintenance", storage.ReachMaintenance, problem.RepositoryBusy},
		{"offline", storage.ReachOffline, problem.AssetOffline},
		{"identity error", storage.ReachIdentityError, problem.AssetOffline},
		{"recovery required", storage.ReachRecoveryRequired, problem.AssetOffline},
	} {
		aid := w.add(alice, asset.Photo, "r-"+c.name+".jpg", "image/jpeg", "r.jpg", photoBytes)
		w.with(aid, func(l *store.Located) {
			l.Places[0].Repository.Reachability = c.reach
			// the catalog's copy stays active: the row the open reads is not
		})
		if _, err := w.original(session(alice), aid); refusal(t, err) != c.want {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
	// A Repository whose root is gone is offline (amendment 472).
	rooted := w.add(alice, asset.Photo, "root.jpg", "image/jpeg", "root.jpg", photoBytes)
	if err := os.RemoveAll(w.fix.Dir); err != nil {
		t.Fatal(err)
	}
	if _, err := w.original(session(alice), rooted); refusal(t, err) != problem.AssetOffline {
		t.Errorf("root gone: %v", err)
	}
}

// With two copies, the first that opens serves (legacy: OpenAsset).
func TestOriginalUsesTheFirstCopyThatOpens(t *testing.T) {
	w := newWorld(t)
	aid := w.add(alice, asset.Photo, "second.jpg", "image/jpeg", "a.jpg", photoBytes)
	w.with(aid, func(l *store.Located) {
		bad := l.Places[0]
		bad.Path = "first.jpg" // not on disk
		l.Places = []store.Place{bad, l.Places[0]}
	})
	st, err := w.reads.Original(nil, dl, session(alice), aid)
	if err != nil {
		t.Fatal(err)
	}
	if rec := w.serve(st, "GET", nil); rec.Code != 200 || rec.Body.Len() != 1024 {
		t.Errorf("served %d %d", rec.Code, rec.Body.Len())
	}
}

func (w *world) thumbnail(aid id.ID, size pipeline.ThumbnailSize, data []byte) {
	w.t.Helper()
	l := w.cat.located[aid]
	t := store.ThumbnailPlace{Repository: w.row}
	t.Asset, t.Size, t.Fence, t.Version, t.Name, t.MimeType, t.Repository = aid, size, l.Content, pipeline.Version, size.FileName(), size.MimeType(), w.row
	w.cat.thumbs[aid] = t
	w.artifact(l.Content, "derivatives", size.FileName(), data)
}

// The thumbnail's validator is its ETag; the conditional answers are
// http.ServeContent's, as recorded: an exact, a weak and a listed ETag match,
// a stale one does not, and a 304 carries the ETag and no Last-Modified.
func TestThumbnailValidators(t *testing.T) {
	w := newWorld(t)
	aid := w.add(alice, asset.Photo, "a.jpg", "image/jpeg", "a.jpg", photoBytes)
	webp := []byte("RIFF....WEBPVP8 payload")
	w.thumbnail(aid, pipeline.Small, webp)
	st, err := w.reads.Thumbnail(nil, dl, session(alice), aid, pipeline.Small, "")
	if err != nil {
		t.Fatal(err)
	}
	first := w.serve(st, "GET", nil)
	etag := first.Header().Get("ETag")
	if first.Code != 200 || !bytes.Equal(first.Body.Bytes(), webp) {
		t.Fatalf("GET = %d %q", first.Code, first.Body)
	}
	if !strings.HasPrefix(etag, `"`+aid.String()[:8]+`-small-`) || !strings.HasSuffix(etag, `"`) {
		t.Errorf("ETag = %s", etag)
	}
	for name, want := range map[string]string{
		"Cache-Control": "private, max-age=86400, must-revalidate", "Content-Type": "image/webp", "Vary": "Accept-Encoding", "Accept-Ranges": "bytes",
	} {
		if got := first.Header().Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if first.Header().Get("Last-Modified") == "" {
		t.Error("no Last-Modified on the 200")
	}
	for _, c := range []struct {
		name   string
		method string
		header map[string]string
		code   int
	}{
		{"exact", "GET", map[string]string{"If-None-Match": etag}, 304},
		{"exact HEAD", "HEAD", map[string]string{"If-None-Match": etag}, 304},
		{"exact with a range", "GET", map[string]string{"If-None-Match": etag, "Range": "bytes=0-3"}, 304},
		{"weak", "GET", map[string]string{"If-None-Match": "W/" + etag}, 304},
		{"list", "GET", map[string]string{"If-None-Match": `"stale", ` + etag}, 304},
		{"stale", "GET", map[string]string{"If-None-Match": `"stale"`}, 200},
		{"another size's", "GET", map[string]string{"If-None-Match": strings.Replace(etag, "-small-", "-large-", 1)}, 200},
		{"not modified since", "GET", map[string]string{"If-Modified-Since": "Fri, 01 Jan 2100 00:00:00 GMT"}, 304},
		{"range", "GET", map[string]string{"Range": "bytes=0-15"}, 206},
	} {
		// The route hands the operation the request's If-None-Match.
		st, err := w.reads.Thumbnail(nil, dl, session(alice), aid, pipeline.Small, c.header["If-None-Match"])
		if err != nil {
			t.Fatal(err)
		}
		rec := w.serve(st, c.method, c.header)
		if rec.Code != c.code {
			t.Errorf("%s: %d, want %d", c.name, rec.Code, c.code)
		}
		if got := rec.Header().Get("Cache-Control"); got != "private, max-age=86400, must-revalidate" {
			t.Errorf("%s: Cache-Control = %q", c.name, got)
		}
		if c.code == 304 {
			if rec.Header().Get("ETag") != etag || rec.Header().Get("Last-Modified") != "" || rec.Header().Get("Content-Type") != "" ||
				rec.Body.Len() != 0 {
				t.Errorf("%s: 304 headers = %v", c.name, rec.Header())
			}
		}
	}
}

func TestThumbnailRefusals(t *testing.T) {
	w := newWorld(t)
	aid := w.add(alice, asset.Photo, "a.jpg", "image/jpeg", "a.jpg", photoBytes)
	if _, err := w.reads.Thumbnail(nil, dl, session(alice), aid, pipeline.Small, ""); refusal(t, err) != problem.AboutNotFound {
		t.Errorf("none made: %v", err)
	}
	if _, err := w.reads.Thumbnail(nil, dl, session(alice), id.Nth(9999), pipeline.Small, ""); refusal(t, err) != problem.AboutNotFound {
		t.Errorf("unknown asset: %v", err)
	}
	w.thumbnail(aid, pipeline.Small, []byte("x"))
	if _, err := w.reads.Thumbnail(nil, dl, session(bob), aid, pipeline.Small, ""); refusal(t, err) != problem.OutOfScope {
		t.Errorf("another user: %v", err)
	}
	if _, err := w.reads.Thumbnail(nil, dl, session(alice), aid, pipeline.Medium, ""); refusal(t, err) != problem.AboutNotFound {
		t.Errorf("another size: %v", err)
	}
	// The row is there and the file is not: not found, with none of the
	// headers of a thumbnail on the answer.
	p, err := os.ReadDir(filepath.Join(w.fix.Dir, ".lumilio", "cache", "artifacts"))
	if err != nil || len(p) != 1 {
		t.Fatalf("artifacts = %v %v", p, err)
	}
	if err := os.RemoveAll(filepath.Join(w.fix.Dir, ".lumilio", "cache", "artifacts", p[0].Name())); err != nil {
		t.Fatal(err)
	}
	st, err := w.reads.Thumbnail(nil, dl, session(alice), aid, pipeline.Small, "")
	if err != nil {
		t.Fatal(err)
	}
	rec, err := w.try(st, "GET", nil)
	if refusal(t, err) != problem.AboutNotFound {
		t.Errorf("file gone: %v", err)
	}
	if len(rec.Header()) != 0 || rec.Body.Len() != 0 {
		t.Errorf("a refused open wrote %v %q", rec.Header(), rec.Body)
	}
	// An offline Repository is an internal error for a thumbnail (legacy
	// answered 500: only ErrRepositoryUnresolved was a 409, assetmedia.go:239-250);
	// a busy one is busy.
	w.thumbnail(aid, pipeline.Small, []byte("x"))
	w.cat.thumbs[aid] = func() store.ThumbnailPlace {
		t := w.cat.thumbs[aid]
		t.Repository.Reachability = storage.ReachOffline
		return t
	}()
	_, offErr := w.thumbnailServed(session(alice), aid, pipeline.Small)
	var offRef problem.Refusal
	if offErr == nil || errors.As(offErr, &offRef) || !errors.Is(offErr, repofs.ErrOffline) {
		t.Errorf("offline thumbnail: %v, want the unrefused offline error (500)", offErr)
	}
	for _, c := range []struct {
		reach storage.ReachState
		want  problem.Code
	}{{storage.ReachMaintenance, problem.RepositoryBusy}} {
		w.cat.thumbs[aid] = func() store.ThumbnailPlace {
			t := w.cat.thumbs[aid]
			t.Repository.Reachability = c.reach
			return t
		}()
		if _, err := w.thumbnailServed(session(alice), aid, pipeline.Small); refusal(t, err) != c.want {
			t.Errorf("%s: %v, want %q", c.reach, err, c.want)
		}
	}
	// A thumbnail needs no availability: a trashed Asset's is served while the file is there.
	w.with(aid, func(l *store.Located) { l.Lifecycle = asset.LifecycleTrashed })
	w.thumbnail(aid, pipeline.Small, []byte("x"))
	if rec, err := w.thumbnailServed(session(alice), aid, pipeline.Small); err != nil || rec.Code != 200 || rec.Body.String() != "x" {
		t.Errorf("trashed: %v", err)
	}
}

// thumbnailServed asks for a thumbnail and serves it: the refusal of either.
func (w *world) thumbnailServed(req ops.Request, aid id.ID, size pipeline.ThumbnailSize) (*httptest.ResponseRecorder, error) {
	w.t.Helper()
	st, err := w.reads.Thumbnail(nil, dl, req, aid, size, "")
	if err != nil {
		return nil, err
	}
	return w.try(st, "GET", nil)
}

func TestWebMediaPinning(t *testing.T) {
	w := newWorld(t)
	clip := w.add(alice, asset.Video, "clip.mov", "video/quicktime", "clip.mov", photoBytes)
	web := []byte(strings.Repeat("W", 300))
	call := func(aid id.ID, kind ops.WebKind, v media.Variant, req ops.Request) (ops.Web, error) {
		return w.reads.Web(nil, w.streams(), dl, req, aid, kind, v)
	}
	// Nothing transcoded yet: the unpinned URL redirects to the original, the web
	// variant is not found, the original variant is served.
	if got, err := call(clip, ops.WebVideo, media.Unpinned, session(alice)); err != nil || got.Redirect != media.Original {
		t.Errorf("before: %+v %v", got, err)
	}
	before, err := call(clip, ops.WebVideo, media.Web, session(alice))
	if err != nil {
		t.Fatalf("web before: %v", err)
	}
	if rec, err := w.try(before.Stream, "GET", nil); refusal(t, err) != problem.AboutNotFound || len(rec.Header()) != 0 {
		t.Errorf("web before: %v %v", err, rec.Header())
	}
	w.artifact(w.cat.located[clip].Content, "transcode", "web.mp4", web)
	if got, err := call(clip, ops.WebVideo, media.Unpinned, session(alice)); err != nil || got.Redirect != media.Web {
		t.Errorf("after: %+v %v", got, err)
	}
	got, err := call(clip, ops.WebVideo, media.Web, session(alice))
	if err != nil || got.Redirect != media.Unpinned {
		t.Fatalf("web: %+v %v", got, err)
	}
	rec := w.serve(got.Stream, "GET", map[string]string{"Range": "bytes=0-99"})
	if rec.Code != 206 || rec.Body.Len() != 100 || rec.Header().Get("Content-Type") != "video/mp4" || rec.Header().Get("Cache-Control") != "private, max-age=86400" ||
		rec.Header().Get("Accept-Ranges") != "bytes" || rec.Header().Get("Content-Disposition") != "" {
		t.Errorf("web range = %d %d %v", rec.Code, rec.Body.Len(), rec.Header())
	}
	// The whole web version, and a 304 against its modification time, keep the
	// private Cache-Control (amendment 571 (c)).
	full := w.serve(got.Stream, "GET", nil)
	if full.Code != 200 || full.Body.Len() != 300 || full.Header().Get("Cache-Control") != "private, max-age=86400" {
		t.Errorf("web = %d %d %v", full.Code, full.Body.Len(), full.Header())
	}
	if rec := w.serve(got.Stream, "GET", map[string]string{"If-Modified-Since": "Fri, 01 Jan 2100 00:00:00 GMT"}); rec.Code != 304 ||
		rec.Body.Len() != 0 || rec.Header().Get("Cache-Control") != "private, max-age=86400" {
		t.Errorf("web 304 = %d %v", rec.Code, rec.Header())
	}
	// A range past the end is 416 with the validators' headers cleared and the
	// explicit Accept-Ranges kept (recorded: browse-media-web).
	rec = w.serve(got.Stream, "GET", map[string]string{"Range": "bytes=99999999-"})
	if rec.Code != 416 || rec.Header().Get("Content-Range") != "bytes */300" || rec.Header().Get("Accept-Ranges") != "bytes" ||
		rec.Header().Get("Cache-Control") != "" || rec.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Errorf("web range past the end = %d %v", rec.Code, rec.Header())
	}
	// The original variant is the original, typed as a web video.
	got, err = call(clip, ops.WebVideo, media.Original, session(alice))
	if err != nil {
		t.Fatal(err)
	}
	rec = w.serve(got.Stream, "GET", nil)
	if rec.Code != 200 || rec.Body.Len() != 1024 || rec.Header().Get("Content-Type") != "video/mp4" || rec.Header().Get("Content-Length") != "1024" ||
		rec.Header().Get("Cache-Control") != "private, max-age=86400" {
		t.Errorf("original variant = %d %d %v", rec.Code, rec.Body.Len(), rec.Header())
	}
	// A pinned URL names the file now there: a change of the derivative changes the bytes behind it.
	w.artifact(w.cat.located[clip].Content, "transcode", "web.mp4", []byte("replaced"))
	got, _ = call(clip, ops.WebVideo, media.Web, session(alice))
	if rec = w.serve(got.Stream, "GET", nil); rec.Body.String() != "replaced" {
		t.Errorf("after a change = %q", rec.Body)
	}
	// The kind of the route is the kind of the Asset; a photo is not a video.
	photo := w.add(alice, asset.Photo, "p.jpg", "image/jpeg", "p.jpg", photoBytes)
	for _, v := range []media.Variant{media.Unpinned, media.Web, media.Original} {
		if _, err := call(photo, ops.WebVideo, v, session(alice)); refusal(t, err) != problem.AboutBadRequest {
			t.Errorf("photo as video (%q): %v", v, err)
		}
		if _, err := call(clip, ops.WebAudio, v, session(alice)); refusal(t, err) != problem.AboutBadRequest {
			t.Errorf("clip as audio (%q): %v", v, err)
		}
	}
	// Access comes before the kind, availability before the files.
	if _, err := call(photo, ops.WebVideo, media.Unpinned, session(bob)); refusal(t, err) != problem.OutOfScope {
		t.Errorf("another user: %v", err)
	}
	w.with(clip, func(l *store.Located) { l.Lifecycle = asset.LifecycleTrashed })
	if _, err := call(clip, ops.WebVideo, media.Unpinned, session(alice)); refusal(t, err) != problem.AssetTrashed {
		t.Errorf("trashed: %v", err)
	}
}

func TestWebAudioTypes(t *testing.T) {
	w := newWorld(t)
	flac := w.add(alice, asset.Audio, "t.flac", "audio/flac", "t.flac", photoBytes)
	bare := w.add(alice, asset.Audio, "u.mp3", "", "u.mp3", photoBytes)
	unknown := w.add(alice, asset.Audio, "v.zzz", " ", "v.zzz", photoBytes)
	w.artifact(w.cat.located[flac].Content, "transcode", "web.mp3", []byte("mp3 bytes"))
	for _, c := range []struct {
		name    string
		aid     id.ID
		variant media.Variant
		want    string
	}{
		{"web", flac, media.Web, "audio/mpeg"},
		{"original", flac, media.Original, "audio/flac"},
		{"original with no recorded type", bare, media.Original, "audio/mpeg"},
		{"original of an unknown type", unknown, media.Original, "application/octet-stream"},
	} {
		got, err := w.reads.Web(nil, w.streams(), dl, session(alice), c.aid, ops.WebAudio, c.variant)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		rec := w.serve(got.Stream, "GET", nil)
		if ct := rec.Header().Get("Content-Type"); ct != c.want {
			t.Errorf("%s: Content-Type = %q, want %q", c.name, ct, c.want)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "private, max-age=86400" {
			t.Errorf("%s: Cache-Control = %q", c.name, cc)
		}
		if rec := w.serve(got.Stream, "GET", map[string]string{"Range": "bytes=0-3"}); rec.Code != 206 || rec.Header().Get("Cache-Control") != "private, max-age=86400" {
			t.Errorf("%s: range = %d %v", c.name, rec.Code, rec.Header())
		}
	}
}

func TestExportEncodesEveryFormatWithItsBounds(t *testing.T) {
	w := newWorld(t)
	aid := w.add(alice, asset.Photo, "a.jpg", "image/jpeg", "photo-a.jpg", jpegOf(t, 64, 48))
	for _, c := range []struct {
		format        string
		maxW, maxH    int
		mime, name    string
		width, height int
	}{
		{"jpeg", 0, 0, "image/jpeg", "photo-a.jpg", 64, 48},
		{"JPG", 0, 0, "image/jpeg", "photo-a.jpg", 64, 48},
		{"png", 0, 0, "image/png", "photo-a.png", 64, 48},
		{" webp ", 0, 0, "image/webp", "photo-a.webp", 64, 48},
		{"jpeg", 32, 0, "image/jpeg", "photo-a.jpg", 32, 24},
		{"png", 0, 12, "image/png", "photo-a.png", 12, 9},
		{"webp", 500, 500, "image/webp", "photo-a.webp", 64, 48},
	} {
		x, err := media.ParseExport(c.format, 0, int64(c.maxW), int64(c.maxH), "")
		if err != nil {
			t.Fatal(err)
		}
		out, err := w.reads.Export(nil, w.streams(), dl, session(alice), aid, x)
		if err != nil {
			t.Fatalf("%s: %v", c.format, err)
		}
		width, height, err := vips.Dimensions(out.Data)
		if err != nil || out.MIME != c.mime || out.Name != c.name || width != c.width || height != c.height {
			t.Errorf("%s %dx%d: %s %q %dx%d %v", c.format, c.maxW, c.maxH, out.MIME, out.Name, width, height, err)
		}
	}
	x, _ := media.ParseExport("png", 0, 0, 0, "Paris")
	if out, err := w.reads.Export(nil, w.streams(), dl, session(alice), aid, x); err != nil || out.Name != "Paris.png" {
		t.Errorf("named = %q %v", out.Name, err)
	}
}

// The export reads the original and nothing else (INV-77): the file is as it was.
func TestExportLeavesTheOriginalAlone(t *testing.T) {
	w := newWorld(t)
	data := jpegOf(t, 32, 32)
	aid := w.add(alice, asset.Photo, "a.jpg", "image/jpeg", "a.jpg", data)
	x, _ := media.ParseExport("webp", 50, 16, 16, "")
	if _, err := w.reads.Export(nil, w.streams(), dl, session(alice), aid, x); err != nil {
		t.Fatal(err)
	}
	if after, err := os.ReadFile(filepath.Join(w.fix.Dir, "a.jpg")); err != nil || !bytes.Equal(after, data) {
		t.Errorf("original changed: %v", err)
	}
}

func TestExportRefusals(t *testing.T) {
	w := newWorld(t)
	clip := w.add(alice, asset.Video, "c.mp4", "video/mp4", "c.mp4", photoBytes)
	text := w.add(alice, asset.Photo, "t.jpg", "image/jpeg", "t.jpg", []byte("not an image"))
	empty := w.add(alice, asset.Photo, "e.jpg", "image/jpeg", "e.jpg", nil)
	x, _ := media.ParseExport("jpeg", 0, 0, 0, "")
	for _, c := range []struct {
		name string
		aid  id.ID
		req  ops.Request
		want problem.Code
	}{
		{"a clip", clip, session(alice), problem.AboutUnprocessableEntity},
		{"bytes that are no image", text, session(alice), problem.AboutUnprocessableEntity},
		{"an empty file", empty, session(alice), problem.AboutUnprocessableEntity},
		{"unknown", id.Nth(9999), session(alice), problem.AboutNotFound},
		{"another user", text, session(bob), problem.OutOfScope},
		{"nobody", text, ops.Request{}, problem.AboutUnauthorized},
	} {
		if _, err := w.reads.Export(nil, w.streams(), dl, c.req, c.aid, x); refusal(t, err) != c.want {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
	// No availability is asked: a trashed Asset has no present file, which is
	// an internal error and not asset/trashed (legacy: LocalAssetPath).
	gone := w.add(alice, asset.Photo, "g.jpg", "image/jpeg", "g.jpg", jpegOf(t, 8, 8))
	w.with(gone, func(l *store.Located) { l.Lifecycle = asset.LifecycleTrashed; l.Places = nil })
	_, err := w.reads.Export(nil, w.streams(), dl, session(alice), gone, x)
	if err == nil {
		t.Fatal("exported a trashed asset")
	}
	var r problem.Refusal
	if strings.Contains(err.Error(), "trashed") || (asRefusal(err, &r) && r.Code != "") {
		t.Errorf("trashed export = %v", err)
	}
	// An offline Repository is the untyped 409 here, busy is busy.
	off := w.add(alice, asset.Photo, "o.jpg", "image/jpeg", "o.jpg", jpegOf(t, 8, 8))
	w.with(off, func(l *store.Located) { l.Places[0].Repository.Reachability = storage.ReachOffline })
	if _, err := w.reads.Export(nil, w.streams(), dl, session(alice), off, x); refusal(t, err) != problem.AboutConflict {
		t.Errorf("offline: %v", err)
	}
	w.with(off, func(l *store.Located) { l.Places[0].Repository.Reachability = storage.ReachMaintenance })
	if _, err := w.reads.Export(nil, w.streams(), dl, session(alice), off, x); refusal(t, err) != problem.RepositoryBusy {
		t.Errorf("busy: %v", err)
	}
}

func readZip(t *testing.T, data []byte) map[string]string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("zip: %v", err)
	}
	out := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(rc)
		_ = rc.Close()
		out[f.Name] = string(b)
	}
	return out
}

func TestArchiveCarriesTheOriginalsUnderUniqueNames(t *testing.T) {
	w := newWorld(t)
	a := w.add(alice, asset.Photo, "x/IMG.jpg", "image/jpeg", "IMG.jpg", []byte("first"))
	b := w.add(alice, asset.Photo, "y/IMG.jpg", "image/jpeg", "IMG.jpg", []byte("second"))
	c := w.add(alice, asset.Audio, "z/track.flac", "audio/flac", "../track.flac", []byte("third"))
	entries, err := w.archive(session(alice), []string{a.String(), " " + b.String() + " ", c.String()})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	w.reads.WriteArchive(w.streams(), &buf, entries)
	got := readZip(t, buf.Bytes())
	want := map[string]string{"IMG.jpg": "first", "IMG (2).jpg": "second", "track.flac": "third"}
	if len(got) != len(want) {
		t.Fatalf("archive = %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("entry %q = %q, want %q", k, got[k], v)
		}
	}
}

// Every Asset is read, let in and asked for its availability before the first
// byte is written: a refusal of the third is a Problem, not a broken archive.
func TestArchiveRefusesBeforeItWritesAnything(t *testing.T) {
	w := newWorld(t)
	a := w.add(alice, asset.Photo, "a.jpg", "image/jpeg", "a.jpg", []byte("a"))
	b := w.add(bob, asset.Photo, "b.jpg", "image/jpeg", "b.jpg", []byte("b"))
	gone := w.add(alice, asset.Photo, "t.jpg", "image/jpeg", "t.jpg", []byte("t"))
	w.with(gone, func(l *store.Located) { l.Lifecycle = asset.LifecycleTrashed })
	for _, c := range []struct {
		name string
		ids  []string
		want problem.Code
	}{
		{"malformed", []string{a.String(), "nope"}, problem.AboutBadRequest},
		{"blank", []string{a.String(), " "}, problem.AboutBadRequest},
		{"unknown", []string{a.String(), id.Nth(9999).String()}, problem.AboutNotFound},
		{"another user's", []string{a.String(), b.String()}, problem.OutOfScope},
		{"trashed", []string{a.String(), gone.String()}, problem.AssetTrashed},
	} {
		if _, err := w.archive(session(alice), c.ids); refusal(t, err) != c.want {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
	if _, err := w.archive(ops.Request{}, []string{a.String()}); refusal(t, err) != problem.AboutUnauthorized {
		t.Errorf("nobody: %v", err)
	}
}

// A file that went missing after the check ends the archive where it is: the
// entries before it are whole and the archive is closed (legacy: the stream's
// goroutine closed the writer and returned).
func TestArchiveEndsAtAFileThatIsGone(t *testing.T) {
	w := newWorld(t)
	a := w.add(alice, asset.Photo, "a.jpg", "image/jpeg", "a.jpg", []byte("alpha"))
	b := w.add(alice, asset.Photo, "b.jpg", "image/jpeg", "b.jpg", []byte("beta"))
	c := w.add(alice, asset.Photo, "c.jpg", "image/jpeg", "c.jpg", []byte("gamma"))
	entries, err := w.archive(session(alice), []string{a.String(), b.String(), c.String()})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(w.fix.Dir, "b.jpg")); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	w.reads.WriteArchive(w.streams(), &buf, entries)
	got := readZip(t, buf.Bytes())
	if len(got) != 1 || got["a.jpg"] != "alpha" {
		t.Errorf("archive = %v", got)
	}
}

func TestNowIsTheClocks(t *testing.T) {
	w := newWorld(t)
	if got := w.reads.Now(); !got.Equal(epoch) {
		t.Errorf("Now = %v", got)
	}
}

// The model's closed set of export formats is the one libvips encodes: every
// name the model accepts is one the encoder accepts, and the encoder's media
// type and extension are the model's.
func TestExportFormatsAreTheEncoders(t *testing.T) {
	data := jpegOf(t, 8, 8)
	for _, f := range media.ExportFormats {
		for _, name := range f.Names {
			if !vips.IsExportFormat(name) {
				t.Errorf("%s is a model format and not an encoder's", name)
			}
			out, err := vips.Export(data, name, 0, 0, 0)
			if err != nil || out.MIME != f.MIME || out.Ext != f.Ext {
				t.Errorf("%s: %q %q %v, want %q %q", name, out.MIME, out.Ext, err, f.MIME, f.Ext)
			}
		}
	}
	for _, name := range []string{"gif", "tiff", "bmp", ""} {
		if _, ok := media.FormatOf(name); ok || vips.IsExportFormat(name) {
			t.Errorf("%q is a format", name)
		}
	}
}

// The store seam holds nothing and refuses a read with no request reader (DESIGN 9.3).
func TestTheReadCatalogNeedsTheRequestsReader(t *testing.T) {
	c := ops.NewReadCatalog()
	if _, err := c.OwnerOf(nil, dl, id.Nth(1)); err == nil {
		t.Error("OwnerOf with no reader")
	}
	if _, err := c.Locate(nil, access.Stamper{}, dl, owner.Of(alice), id.Nth(1)); err == nil {
		t.Error("Locate with no reader")
	}
	if _, err := c.Thumbnail(nil, access.Stamper{}, dl, owner.Of(alice), id.Nth(1), pipeline.Small); err == nil {
		t.Error("Thumbnail with no reader")
	}
}

// One admitted handle per response (DESIGN 9.5): the open that decides the
// answer is the open that serves it, and the handle is released when the copy
// ends. A 304 and a failed open hold none past the call.
func TestEachResponseAdmitsOneHandle(t *testing.T) {
	w := newWorld(t)
	aid := w.add(alice, asset.Photo, "a.jpg", "image/jpeg", "a.jpg", photoBytes)
	w.thumbnail(aid, pipeline.Small, []byte("thumb"))
	clip := w.add(alice, asset.Video, "c.mov", "video/quicktime", "c.mov", photoBytes)
	count := func(name string, want int, f func()) {
		t.Helper()
		w.admit.admitted, w.admit.released = nil, 0
		f()
		if len(w.admit.admitted) != want || w.admit.released != want {
			t.Errorf("%s: %d admitted, %d released, want %d", name, len(w.admit.admitted), w.admit.released, want)
		}
	}
	count("original", 1, func() {
		if rec, err := w.original(session(alice), aid); err != nil || rec.Code != 200 {
			t.Errorf("original: %v", err)
		}
	})
	var etag string
	count("thumbnail", 1, func() {
		rec, err := w.thumbnailServed(session(alice), aid, pipeline.Small)
		if err != nil || rec.Code != 200 {
			t.Fatalf("thumbnail: %v", err)
		}
		etag = rec.Header().Get("ETag")
	})
	count("thumbnail 304", 1, func() {
		st, err := w.reads.Thumbnail(nil, dl, session(alice), aid, pipeline.Small, etag)
		if err != nil {
			t.Fatal(err)
		}
		if rec := w.serve(st, "GET", map[string]string{"If-None-Match": etag}); rec.Code != 304 {
			t.Errorf("304: %d", rec.Code)
		}
	})
	count("original variant", 1, func() {
		got, err := w.reads.Web(nil, w.streams(), dl, session(alice), clip, ops.WebVideo, media.Original)
		if err != nil {
			t.Fatal(err)
		}
		w.serve(got.Stream, "GET", nil)
	})
	// The web variant and the unpinned URL open the original and then the
	// derivative under one handle (amendment 528).
	w.artifact(w.cat.located[clip].Content, "transcode", "web.mp4", []byte("web"))
	count("web variant", 1, func() {
		got, err := w.reads.Web(nil, w.streams(), dl, session(alice), clip, ops.WebVideo, media.Web)
		if err != nil {
			t.Fatal(err)
		}
		if rec := w.serve(got.Stream, "GET", nil); rec.Code != 200 || rec.Body.String() != "web" {
			t.Errorf("web variant: %d %q", rec.Code, rec.Body)
		}
	})
	count("unpinned web URL", 1, func() {
		if got, err := w.reads.Web(nil, w.streams(), dl, session(alice), clip, ops.WebVideo, media.Unpinned); err != nil || got.Redirect != media.Web {
			t.Errorf("unpinned: %+v %v", got, err)
		}
	})
	untranscoded := w.add(alice, asset.Video, "u.mov", "video/quicktime", "u.mov", photoBytes)
	w.with(untranscoded, func(l *store.Located) { l.Content = id.ID{} })
	count("unpinned web URL with no content", 1, func() {
		if got, err := w.reads.Web(nil, w.streams(), dl, session(alice), untranscoded, ops.WebVideo, media.Unpinned); err != nil || got.Redirect != media.Original {
			t.Errorf("unpinned, no content: %+v %v", got, err)
		}
	})
	count("web variant with no content", 1, func() {
		if _, err := w.reads.Web(nil, w.streams(), dl, session(alice), untranscoded, ops.WebVideo, media.Web); refusal(t, err) != problem.AboutNotFound {
			t.Errorf("web variant, no content: %v", err)
		}
	})
	count("export", 1, func() {
		img := w.add(alice, asset.Photo, "x.jpg", "image/jpeg", "x.jpg", jpegOf(t, 8, 8))
		x, _ := media.ParseExport("png", 0, 0, 0, "")
		if _, err := w.reads.Export(nil, w.streams(), dl, session(alice), img, x); err != nil {
			t.Error(err)
		}
	})
	count("archive of two", 2, func() {
		entries, err := w.archive(session(alice), []string{aid.String(), clip.String()})
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		w.reads.WriteArchive(w.streams(), &buf, entries)
	})
}

// A barrier entered after the catalog was read refuses the open: the answer is
// the admission's, busy, and nothing of the file is written.
func TestABarrierAtTheOpenIsBusy(t *testing.T) {
	w := newWorld(t)
	aid := w.add(alice, asset.Photo, "a.jpg", "image/jpeg", "a.jpg", photoBytes)
	st, err := w.reads.Original(nil, dl, session(alice), aid)
	if err != nil {
		t.Fatal(err)
	}
	w.admit.open = 1
	if rec := w.serve(st, "GET", nil); rec.Code != 200 {
		t.Fatalf("first: %d", rec.Code)
	}
	rec, err := w.try(st, "GET", nil)
	if refusal(t, err) != problem.RepositoryBusy || len(rec.Header()) != 0 || rec.Body.Len() != 0 {
		t.Errorf("under the barrier: %v %v %d", err, rec.Header(), rec.Body.Len())
	}
}

// A barrier entered once the response's one handle was admitted refuses none
// of its opens: the web variant serves the derivative and the unpinned URL
// observes it under the handle that opened the original, as the old
// OpenVariant did (amendment 528; legacy: assetfiles.go:63-90). The next
// response is refused busy at its admission.
func TestABarrierAfterTheAdmissionRefusesNoOpenOfTheWebMedia(t *testing.T) {
	w := newWorld(t)
	clip := w.add(alice, asset.Video, "c.mov", "video/quicktime", "c.mov", photoBytes)
	w.artifact(w.cat.located[clip].Content, "transcode", "web.mp4", []byte("web"))
	web, err := w.reads.Web(nil, w.streams(), dl, session(alice), clip, ops.WebVideo, media.Web)
	if err != nil {
		t.Fatal(err)
	}
	w.admit.open = 1
	if rec := w.serve(web.Stream, "GET", nil); rec.Code != 200 || rec.Body.String() != "web" {
		t.Errorf("web variant: %d %q", rec.Code, rec.Body)
	}
	if _, err := w.try(web.Stream, "GET", nil); refusal(t, err) != problem.RepositoryBusy {
		t.Errorf("the next web variant: %v", err)
	}
	w.admit.admitted, w.admit.released = nil, 0
	if got, err := w.reads.Web(nil, w.streams(), dl, session(alice), clip, ops.WebVideo, media.Unpinned); err != nil || got.Redirect != media.Web {
		t.Errorf("unpinned: %+v %v", got, err)
	}
	if _, err := w.reads.Web(nil, w.streams(), dl, session(alice), clip, ops.WebVideo, media.Unpinned); refusal(t, err) != problem.RepositoryBusy {
		t.Errorf("the next unpinned: %v", err)
	}
}

// The row's reachability is decided by repofs after the barrier admitted the
// handle (DESIGN 11, amendment 529): an offline row is admitted, refused
// offline and released, and the next place is tried. Every place is tried in
// order, the failures joined under the asset's unavailability (legacy:
// locations/resolver.go:77-114, storage/repository_fs.go:124-139).
func TestEveryPresentFileIsTriedInOrder(t *testing.T) {
	w := newWorld(t)
	aid := w.add(alice, asset.Photo, "second.jpg", "image/jpeg", "a.jpg", photoBytes)
	w.with(aid, func(l *store.Located) {
		off := l.Places[0]
		off.Repository.Reachability = storage.ReachOffline
		unknown := l.Places[0]
		unknown.Found, unknown.Repository = false, storagestore.Repo{}
		l.Places = []store.Place{off, unknown, l.Places[0]}
	})
	if rec, err := w.original(session(alice), aid); err != nil || rec.Code != 200 || rec.Body.Len() != 1024 {
		t.Fatalf("the third place serves: %v", err)
	}
	if len(w.admit.admitted) != 2 || w.admit.released != 2 {
		t.Errorf("%d handles admitted, %d released: the offline row's is admitted first and released on its refusal", len(w.admit.admitted), w.admit.released)
	}
	// Every place fails: the asset is unavailable, and each failure is kept.
	w.with(aid, func(l *store.Located) { l.Places[2].Path = "gone.jpg" })
	_, err := w.original(session(alice), aid)
	if refusal(t, err) != problem.AssetOffline {
		t.Errorf("all fail, one offline: %v", err)
	}
	if !errors.Is(err, repofs.ErrOffline) || !errors.Is(err, storage.ErrRepositoryNotFound) || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the failures are not all kept: %v", err)
	}
	// With none offline, the asset is missing.
	w.with(aid, func(l *store.Located) { l.Places = l.Places[1:] })
	if _, err := w.original(session(alice), aid); refusal(t, err) != problem.AssetMissing {
		t.Errorf("all fail: %v", err)
	}
}

// A copy whose Repository row cannot be read fails the availability as an
// internal error, not a typed refusal (legacy: assets/availability.go:44-69).
func TestAnUnreadableCopyIsAnInternalError(t *testing.T) {
	w := newWorld(t)
	aid := w.add(alice, asset.Photo, "a.jpg", "image/jpeg", "a.jpg", photoBytes)
	w.with(aid, func(l *store.Located) {
		l.Copies = append(l.Copies, store.Copy{Repository: id.Nth(77)})
	})
	_, err := w.reads.Original(nil, dl, session(alice), aid)
	var r problem.Refusal
	if err == nil || errors.As(err, &r) || !errors.Is(err, storage.ErrRepositoryNotFound) {
		t.Errorf("unreadable copy: %v, want an unrefused error", err)
	}
}

// An empty original is an empty entry of the archive, not a missing one.
func TestArchiveKeepsAnEmptyFile(t *testing.T) {
	w := newWorld(t)
	a := w.add(alice, asset.Photo, "a.jpg", "image/jpeg", "a.jpg", []byte("alpha"))
	e := w.add(alice, asset.Photo, "e.jpg", "image/jpeg", "e.jpg", nil)
	entries, err := w.archive(session(alice), []string{e.String(), a.String()})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	w.reads.WriteArchive(w.streams(), &buf, entries)
	got := readZip(t, buf.Bytes())
	if v, ok := got["e.jpg"]; !ok || v != "" || got["a.jpg"] != "alpha" || len(got) != 2 {
		t.Errorf("archive = %v", got)
	}
}

// A sheet is read in the scope of the one who asks, an administrator's own too;
// what cannot be read is an empty square.
func TestASheetIsReadInTheAskersScope(t *testing.T) {
	w := newWorld(t)
	thumbnail := func(there bool) id.ID {
		aid := w.add(alice, asset.Photo, "a.jpg", "image/jpeg", "a.jpg", photoBytes)
		fence := w.cat.located[aid].Content
		if there {
			w.artifact(fence, "derivatives", "small.webp", jpegOf(t, 90, 60))
		}
		w.cat.thumbs[aid] = store.ThumbnailPlace{Thumbnail: pipelinestore.Thumbnail{Asset: aid, Size: pipeline.Small, Fence: fence,
			Version: pipeline.Version, Name: "small.webp", MimeType: "image/webp", Repository: w.row.ID}, Repository: w.row}
		return aid
	}
	mine, gone := thumbnail(true), thumbnail(false)
	w.tokens["alice-token"] = authops.MediaClaims{User: alice, Role: auth.RoleUser}
	deadline := func() wait.Deadline { return dl }

	sheet, whole, err := w.reads.Sheet(nil, w.streams(), deadline, ops.Request{Token: "alice-token"}, []id.ID{mine, id.Nth(9999), gone, mine})
	if err != nil || whole {
		t.Fatalf("whole %v, %v", whole, err)
	}
	if width, height, err := vips.Dimensions(sheet); err != nil || width != 4*media.SheetEdge || height != media.SheetEdge {
		t.Errorf("%d x %d, %v", width, height, err)
	}
	for _, sc := range w.cat.scopes {
		if sc != owner.Of(alice) {
			t.Errorf("read in %v", sc)
		}
	}
	if _, whole, err := w.reads.Sheet(nil, w.streams(), deadline, session(alice), []id.ID{mine, mine}); err != nil || !whole {
		t.Errorf("whole %v, %v", whole, err)
	}
	w.cat.scopes = nil
	if _, _, err := w.reads.Sheet(nil, w.streams(), deadline, administrator(), []id.ID{mine}); err != nil || w.cat.scopes[0] != owner.Of(admin) {
		t.Errorf("an administrator read in %v, %v", w.cat.scopes, err)
	}
	stop := wait.NewStop(clock.System())
	stop.Cancel()
	if sheet, _, err := w.reads.Sheet(nil, w.streams(), stop.Deadline, session(alice), []id.ID{mine}); err == nil || sheet != nil {
		t.Errorf("a request given up got %d bytes, %v", len(sheet), err)
	}
	if _, _, err := w.reads.Sheet(nil, w.streams(), deadline, ops.Request{}, []id.ID{mine}); refusal(t, err) != problem.AboutUnauthorized {
		t.Errorf("nobody got %v", err)
	}
}
