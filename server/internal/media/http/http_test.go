package http

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	nethttp "net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/httpapitest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/media"
	"lumilio.dev/server/internal/media/ops"
	"lumilio.dev/server/internal/pipeline"
)

var now = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

const admin, alice = owner.UserID(1), owner.UserID(2)

var a1 = id.Nth(11)

// fake scripts what the operations answer and records what a route asked.
type fake struct {
	err error
	web ops.Web
	exp ops.Exported

	calls   []string
	req     ops.Request
	aid     id.ID
	size    pipeline.ThumbnailSize
	inm     string
	kind    ops.WebKind
	variant media.Variant
	x       media.ExportRequest
	raws    []string
	readers []*catalog.Reader
	wrote   int
	sheet   []id.ID
	whole   bool

	// The archive's per-id checks: the clock the handler's deadlines are made
	// on, how far each check moves it, and what each check was handed.
	clk       *clock.Fake
	step      time.Duration
	failAt    string
	deadlines []time.Time
	asked     []time.Time
}

func (f *fake) note(name string, r *catalog.Reader, req ops.Request, aid id.ID) {
	f.calls, f.readers, f.req, f.aid = append(f.calls, name), append(f.readers, r), req, aid
}

func (f *fake) Original(r *catalog.Reader, _ wait.Deadline, req ops.Request, aid id.ID) (ops.Stream, error) {
	f.note("original", r, req, aid)
	return ops.Stream{}, f.err
}

func (f *fake) Thumbnail(r *catalog.Reader, _ wait.Deadline, req ops.Request, aid id.ID, size pipeline.ThumbnailSize, inm string) (ops.Stream, error) {
	f.note("thumbnail", r, req, aid)
	f.size, f.inm = size, inm
	return ops.Stream{}, f.err
}

func (f *fake) Sheet(r *catalog.Reader, _ ops.Streams, deadline func() wait.Deadline, req ops.Request, assets []id.ID) ([]byte, bool, error) {
	f.note("sheet", r, req, assets[0])
	f.sheet, f.deadlines = assets, append(f.deadlines, deadline().At())
	return []byte("sheet"), f.whole, f.err
}

func (f *fake) Web(r *catalog.Reader, _ ops.Streams, _ wait.Deadline, req ops.Request, aid id.ID, kind ops.WebKind, v media.Variant) (ops.Web, error) {
	f.note("web", r, req, aid)
	f.kind, f.variant = kind, v
	return f.web, f.err
}

func (f *fake) Export(r *catalog.Reader, _ ops.Streams, _ wait.Deadline, req ops.Request, aid id.ID, x media.ExportRequest) (ops.Exported, error) {
	f.note("export", r, req, aid)
	f.x = x
	return f.exp, f.err
}

// ArchiveEntry records the id, the deadline it was handed and the instant it
// was asked at, then moves the clock on by step: each id's reads take time.
// failAt, when set, is the id whose check is refused with err; otherwise err
// refuses every id.
func (f *fake) ArchiveEntry(r *catalog.Reader, dl wait.Deadline, req ops.Request, raw string) (ops.Entry, error) {
	f.note("archive", r, req, id.ID{})
	f.raws = append(f.raws, raw)
	f.deadlines = append(f.deadlines, dl.At())
	f.asked = append(f.asked, f.clk.Now())
	f.clk.Advance(f.step)
	if f.failAt != "" && raw != f.failAt {
		return ops.Entry{}, nil
	}
	return ops.Entry{}, f.err
}

func (f *fake) WriteArchive(_ ops.Streams, w io.Writer, _ []ops.Entry) {
	f.wrote++
	zw := zip.NewWriter(w)
	e, _ := zw.Create("a.txt")
	_, _ = e.Write([]byte("hello"))
	_ = zw.Close()
}

func (f *fake) Now() time.Time { return now }

var testReader = &catalog.Reader{}

func newHandler(t *testing.T, f *fake) nethttp.Handler {
	t.Helper()
	if f.clk == nil {
		f.clk = clock.NewFake(now)
	}
	tokens := map[string]httpapi.Principal{"admin": {User: admin, Admin: true}, "alice": {User: alice}}
	h, err := httpapi.Bind(httpapi.Config{
		Registrations: []httpapi.Registration{func(a *httpapi.API) { Register(a, f) }},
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
		Clock: f.clk, IDs: &id.Sequence{}, Reader: testReader,
	})
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	return h
}

func do(h nethttp.Handler, method, path, as, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if as != "" {
		r.Header.Set("Authorization", "Bearer "+as)
	}
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

var assetPath = "/api/v1/assets/" + a1.String()

func TestRegistrationIsTheContractsFragment(t *testing.T) {
	httpapitest.Fragment(t, func(a *httpapi.API) { Register(a, &fake{}) })
}

// The ten operations of the manifest row, in the old registration order
// (legacy: assetmedia.go:60-70).
func TestRegistersItsOperationsInTheOldOrder(t *testing.T) {
	api := httpapi.NewSpecAPI()
	Register(api, &fake{})
	if err := api.Err(); err != nil {
		t.Fatal(err)
	}
	const base = "/api/v1/assets"
	want := []string{"POST " + base + "/download", "GET " + base + "/thumbnail-sheet"}
	for _, m := range []string{"GET", "HEAD"} {
		want = append(want, m+" "+base+"/{id}/thumbnail", m+" "+base+"/{id}/original", m+" "+base+"/{id}/video/web", m+" "+base+"/{id}/audio/web")
	}
	want = append(want, "GET "+base+"/{id}/export")
	if got := api.Operations(); !slices.Equal(got, want) {
		t.Errorf("operations = %v, want %v", got, want)
	}
}

// Every operation is a Read operation, the archive's POST too: it only reads
// originals (INV-77). httpapi.Register refuses only a read marked Write, so the
// access each operation was registered with is read back from what huma
// recorded.
func TestEveryOperationIsRead(t *testing.T) {
	api := httpapi.NewSpecAPI()
	Register(api, &fake{})
	if err := api.Err(); err != nil {
		t.Fatal(err)
	}
	n := 0
	for path, item := range api.OpenAPI().Paths {
		for method, op := range map[string]*huma.Operation{
			nethttp.MethodGet: item.Get, nethttp.MethodHead: item.Head, nethttp.MethodPost: item.Post, nethttp.MethodPut: item.Put,
			nethttp.MethodPatch: item.Patch, nethttp.MethodDelete: item.Delete,
		} {
			if op == nil {
				continue
			}
			n++
			if got := registeredAccess(t, op); got != httpapi.Read {
				t.Errorf("%s %s has access %v", method, path, got)
			}
		}
	}
	if n != 11 {
		t.Errorf("%d operations", n)
	}
}

// registeredAccess is the Access httpapi.Register gave op: the access field of
// the binding it keeps in the operation's metadata for the adapter.
func registeredAccess(t *testing.T, op *huma.Operation) httpapi.Access {
	t.Helper()
	for _, v := range op.Metadata {
		rv := reflect.ValueOf(v)
		if rv.Kind() != reflect.Pointer || rv.Elem().Kind() != reflect.Struct {
			continue
		}
		if f := rv.Elem().FieldByName("access"); f.IsValid() && f.Type() == reflect.TypeFor[httpapi.Access]() {
			return httpapi.Access(f.Uint())
		}
	}
	t.Fatalf("%s %s: no binding with an access in its metadata", op.Method, op.Path)
	return 0
}

// Every route reaches its operation on the request's reader, with the caller
// and the media token of the request, and a refusal is its Problem.
func TestRoutesPassTheCallerTheTokenAndTheReader(t *testing.T) {
	f := &fake{err: problem.Refuse(problem.AboutForbidden, errors.New("no"))}
	h := newHandler(t, f)
	for _, c := range []struct{ method, path, as string }{
		{"GET", assetPath + "/original?mt=%20tok", ""},
		{"HEAD", assetPath + "/original?mt=%20tok", ""},
		{"GET", assetPath + "/thumbnail?mt=%20tok", ""},
		{"HEAD", assetPath + "/thumbnail?mt=%20tok", ""},
		{"GET", assetPath + "/video/web?mt=%20tok", ""},
		{"HEAD", assetPath + "/video/web?mt=%20tok", ""},
		{"GET", assetPath + "/audio/web?mt=%20tok", ""},
		{"HEAD", assetPath + "/audio/web?mt=%20tok", ""},
		{"GET", assetPath + "/export?format=png&mt=%20tok", ""},
		{"POST", "/api/v1/assets/download?mt=%20tok", ""},
	} {
		f.calls, f.readers = nil, nil
		body := ""
		if c.method == "POST" {
			body = `{"asset_ids":["` + a1.String() + `"]}`
		}
		rec := do(h, c.method, c.path, c.as, body)
		if rec.Code != 403 {
			t.Errorf("%s %s = %d", c.method, c.path, rec.Code)
		}
		// Every operation, the archive's POST too, reads on the request's own
		// reader.
		if len(f.calls) != 1 || f.readers[0] != testReader {
			t.Errorf("%s %s: calls %v readers %v", c.method, c.path, f.calls, f.readers)
		}
		if f.req.Caller.Signed || f.req.Token != " tok" {
			t.Errorf("%s %s: request = %+v", c.method, c.path, f.req)
		}
	}
	rec := do(h, "GET", assetPath+"/original", "alice", "")
	if rec.Code != 403 || !f.req.Caller.Signed || f.req.Caller.User != alice || f.req.Caller.Admin || f.aid != a1 {
		t.Errorf("signed in: %d %+v %v", rec.Code, f.req, f.aid)
	}
	do(h, "GET", assetPath+"/original", "admin", "")
	if !f.req.Caller.Admin {
		t.Errorf("administrator: %+v", f.req)
	}
}

func TestMalformedIdentifiersAreBadRequests(t *testing.T) {
	f := &fake{}
	h := newHandler(t, f)
	for _, tail := range []string{"original", "thumbnail", "video/web", "audio/web", "export?format=png"} {
		if rec := do(h, "GET", "/api/v1/assets/nope/"+tail, "alice", ""); rec.Code != 400 {
			t.Errorf("%s = %d", tail, rec.Code)
		}
	}
	if len(f.calls) != 0 {
		t.Errorf("operations called: %v", f.calls)
	}
}

// A sheet is asked for by the bytes of its Assets' ids; one with an empty square
// is kept for a short while only, because the picture may come.
func TestASheetNamesItsAssetsInItsAddress(t *testing.T) {
	want := []id.ID{id.Nth(11), id.Nth(12), id.Nth(13)}
	var raw []byte
	for _, v := range want {
		b, err := hex.DecodeString(strings.ReplaceAll(v.String(), "-", ""))
		if err != nil {
			t.Fatal(err)
		}
		raw = append(raw, b...)
	}
	address := func(raw []byte) string {
		return "/api/v1/assets/thumbnail-sheet?mt=tok&assets=" + base64.RawURLEncoding.EncodeToString(raw)
	}
	for whole, kept := range map[bool]string{true: "private, max-age=86400", false: "private, max-age=300"} {
		f := &fake{whole: whole}
		rec := do(newHandler(t, f), "GET", address(raw), "", "")
		if rec.Code != 200 || rec.Body.String() != "sheet" || rec.Header().Get("Content-Type") != "image/webp" || rec.Header().Get("Cache-Control") != kept {
			t.Errorf("whole %v: %d %v", whole, rec.Code, rec.Header())
		}
		if !slices.Equal(f.sheet, want) || f.req.Token != "tok" {
			t.Errorf("asked for %v with %+v", f.sheet, f.req)
		}
	}
	for _, bad := range []string{address(nil), address(raw[:20]), address(bytes.Repeat(raw[:16], 65)), "/api/v1/assets/thumbnail-sheet?assets=***", "/api/v1/assets/thumbnail-sheet"} {
		f := &fake{}
		if rec := do(newHandler(t, f), "GET", bad, "alice", ""); rec.Code != 400 || len(f.calls) != 0 {
			t.Errorf("%s: %d, calls %v", bad, rec.Code, f.calls)
		}
	}
}

func TestThumbnailSizeDefaultsToMediumAndIsTheEnum(t *testing.T) {
	f := &fake{err: errors.New("stop")}
	h := newHandler(t, f)
	do(h, "GET", assetPath+"/thumbnail", "alice", "")
	if f.size != pipeline.Medium {
		t.Errorf("default size = %q", f.size)
	}
	do(h, "GET", assetPath+"/thumbnail?size=waveform", "alice", "")
	if f.size != pipeline.Waveform || f.inm != "" {
		t.Errorf("size = %q, If-None-Match %q", f.size, f.inm)
	}
	r := httptest.NewRequest(nethttp.MethodGet, assetPath+"/thumbnail?size=small", nil)
	r.Header.Set("If-None-Match", `"abc"`)
	h.ServeHTTP(httptest.NewRecorder(), r)
	if f.size != pipeline.Small || f.inm != `"abc"` {
		t.Errorf("size = %q, If-None-Match %q", f.size, f.inm)
	}
	f.calls = nil
	if rec := do(h, "GET", assetPath+"/thumbnail?size=huge", "alice", ""); rec.Code != 400 || len(f.calls) != 0 {
		t.Errorf("unknown size = %d, calls %v", rec.Code, f.calls)
	}
}

func TestWebRedirect(t *testing.T) {
	f := &fake{web: ops.Web{Redirect: media.Web}}
	h := newHandler(t, f)
	for _, c := range []struct {
		method, path, location string
		kind                   ops.WebKind
	}{
		{"GET", assetPath + "/video/web", "web?variant=web", ops.WebVideo},
		{"HEAD", assetPath + "/video/web", "web?variant=web", ops.WebVideo},
		{"GET", assetPath + "/audio/web?mt=token-value", "web?mt=token-value&variant=web", ops.WebAudio},
	} {
		rec := do(h, c.method, c.path, "alice", "")
		if rec.Code != 307 || rec.Header().Get("Location") != c.location || rec.Header().Get("Cache-Control") != "no-store" || rec.Body.Len() != 0 {
			t.Errorf("%s %s = %d %v %q", c.method, c.path, rec.Code, rec.Header(), rec.Body)
		}
		if f.kind != c.kind || f.variant != media.Unpinned {
			t.Errorf("%s: kind %v variant %q", c.path, f.kind, f.variant)
		}
	}
	do(h, "GET", assetPath+"/video/web?variant=original", "alice", "")
	if f.variant != media.Original {
		t.Errorf("variant = %q", f.variant)
	}
	f.calls = nil
	if rec := do(h, "GET", assetPath+"/video/web?variant=hls", "alice", ""); rec.Code != 400 || len(f.calls) != 0 {
		t.Errorf("unknown variant = %d, calls %v", rec.Code, f.calls)
	}
}

func TestExport(t *testing.T) {
	f := &fake{exp: ops.Exported{Data: []byte("IMG"), MIME: "image/png", Name: `a "b".png`}}
	h := newHandler(t, f)
	rec := do(h, "GET", assetPath+"/export?format=%20PNG&quality=500&max_width=-3&max_height=99999&filename=x", "alice", "")
	if rec.Code != 200 || rec.Body.String() != "IMG" {
		t.Fatalf("export = %d %q", rec.Code, rec.Body)
	}
	for name, want := range map[string]string{
		"Cache-Control": "private, max-age=0", "Content-Type": "image/png", "Content-Length": "3",
		"Content-Disposition": `attachment; filename="a \"b\".png"`,
	} {
		if got := rec.Header().Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if f.x.Format.MIME != "image/png" || f.x.Quality != 100 || f.x.MaxWidth != 0 || f.x.MaxHeight != 60000 || f.x.Filename != "x" {
		t.Errorf("request = %+v", f.x)
	}
	f.calls = nil
	for _, q := range []string{"format=gif", "format=tiff", "format=", "format=%20", "quality=5", "format=png&quality=high"} {
		if rec := do(h, "GET", assetPath+"/export?"+q, "alice", ""); rec.Code != 400 {
			t.Errorf("export?%s = %d", q, rec.Code)
		}
	}
	// The id is checked before the format, both before the Asset is read
	// (legacy: assetmedia.go:444-450).
	if rec := do(h, "GET", "/api/v1/assets/nope/export?format=gif", "alice", ""); rec.Code != 400 {
		t.Errorf("bad id and format = %d %s", rec.Code, rec.Body)
	}
	if len(f.calls) != 0 {
		t.Errorf("operations called: %v", f.calls)
	}
	// The export is registered for GET only. The old router (gin) has no HEAD
	// route for it and its NoRoute handler answers the about:blank 404 Problem
	// for any /api path (legacy: assetmedia.go:425-430, api/spa.go:25-30).
	f.calls = nil
	rec = do(h, "HEAD", assetPath+"/export?format=png", "alice", "")
	if rec.Code != 404 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/problem+json") || len(f.calls) != 0 {
		t.Errorf("HEAD export = %d %q, calls %v; want the 404 problem and no operation", rec.Code, rec.Header().Get("Content-Type"), f.calls)
	}
}

func TestDownload(t *testing.T) {
	f := &fake{}
	h := newHandler(t, f)
	rec := do(h, "POST", "/api/v1/assets/download", "alice", `{"asset_ids":["`+a1.String()+`"," x "]}`)
	if rec.Code != 200 || f.wrote != 1 {
		t.Fatalf("download = %d, wrote %d", rec.Code, f.wrote)
	}
	if !slices.Equal(f.raws, []string{a1.String(), " x "}) {
		t.Errorf("ids = %q", f.raws)
	}
	for name, want := range map[string]string{
		"Cache-Control": "no-store", "Content-Type": "application/zip",
		"Content-Disposition": `attachment; filename="lumilio-assets-20260304-050607.zip"`,
	} {
		if got := rec.Header().Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil || len(zr.File) != 1 {
		t.Errorf("archive: %v", err)
	}
	for _, body := range []string{`{"asset_ids":[]}`, `{}`, `{"asset_ids":null}`, `{"asset_ids":["x"],"more":1}`} {
		f.calls, f.wrote = nil, 0
		if rec := do(h, "POST", "/api/v1/assets/download", "alice", body); rec.Code != 400 || len(f.calls) != 0 {
			t.Errorf("download %s = %d, calls %v", body, rec.Code, f.calls)
		}
	}
	// A refusal is raised before the archive begins.
	f.err = problem.Refuse(problem.AssetTrashed, errors.New("t"))
	f.wrote = 0
	if rec := do(h, "POST", "/api/v1/assets/download", "alice", `{"asset_ids":["`+a1.String()+`"]}`); rec.Code != 409 || f.wrote != 0 {
		t.Errorf("refused = %d, wrote %d", rec.Code, f.wrote)
	}
}

// The archive's pre-check is the handler's loop: one ArchiveEntry per id, in
// the order asked, each under a ReadSnapshot made when its step starts, so a
// long list is not bounded by one budget (DESIGN 6.5, 9.5, amendment 531;
// legacy: assetmedia.go:542-552). The first refusal is the answer, the ids
// after it are not asked, and nothing of the archive is written.
func TestDownloadChecksEachIDUnderItsOwnReadSnapshot(t *testing.T) {
	ids := []string{id.Nth(21).String(), id.Nth(22).String(), id.Nth(23).String()}
	body := `{"asset_ids":["` + strings.Join(ids, `","`) + `"]}`
	f := &fake{step: 4 * time.Second}
	h := newHandler(t, f)
	if rec := do(h, "POST", "/api/v1/assets/download", "alice", body); rec.Code != 200 || f.wrote != 1 {
		t.Fatalf("download = %d, wrote %d", rec.Code, f.wrote)
	}
	if !slices.Equal(f.raws, ids) || len(f.deadlines) != 3 {
		t.Fatalf("ids = %q, deadlines %v", f.raws, f.deadlines)
	}
	for i, at := range f.asked {
		if want := wait.ReadSnapshot.Start(clock.NewFake(at)).At(); !f.deadlines[i].Equal(want) {
			t.Errorf("id %d asked at %v has deadline %v, want its own ReadSnapshot %v", i, at, f.deadlines[i], want)
		}
	}
	if !f.deadlines[2].After(f.deadlines[0]) {
		t.Errorf("the third id's deadline %v is not later than the first's %v", f.deadlines[2], f.deadlines[0])
	}
	f = &fake{err: problem.Refuse(problem.AssetTrashed, errors.New("t")), failAt: ids[1]}
	h = newHandler(t, f)
	if rec := do(h, "POST", "/api/v1/assets/download", "alice", body); rec.Code != 409 || f.wrote != 0 {
		t.Errorf("refused = %d, wrote %d", rec.Code, f.wrote)
	}
	if !slices.Equal(f.raws, ids[:2]) {
		t.Errorf("asked %q, want the ids up to the refused one", f.raws)
	}
}
