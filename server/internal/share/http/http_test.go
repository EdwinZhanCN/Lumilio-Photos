package http

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	nethttp "net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/httpapitest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/media"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/share"
	"lumilio.dev/server/internal/share/ops"
)

var now = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

const admin, alice = owner.UserID(1), owner.UserID(2)

var (
	linkID  = id.Nth(9)
	assetID = id.Nth(11)
	token   = "tok"
	public  = "/api/v1/public/shares/" + token
	links   = "/api/v1/share-links"
)

// fake is both values of the operations; what it answers is set by a test.
type fake struct {
	err     error
	web     ops.Web
	targets []id.ID
	// skip are the targets whose pre-check is not ok.
	skip map[id.ID]bool

	calls   []string
	readers []*catalog.Reader
	// writeRead is the ReadScope of the Call a Write operation was handed.
	writeRead *httpapi.ReadScope
	user      owner.UserID
	raw       string
	tok       string
	size      pipeline.ThumbnailSize
	kind      ops.WebKind
	variant   media.Variant
	limit     int
	offset    int
	subset    []string
	version   string
	created   ops.NewShare
	edit      ops.Edit
	wrote     int
	client    netip.Addr
	log       *slog.Logger
	password  string

	// The archive's per-target checks: the clock the handler's deadlines are
	// made on, how far each check moves it, and what each check was handed.
	clk       *clock.Fake
	step      time.Duration
	entries   []id.ID
	deadlines []time.Time
	asked     []time.Time
}

func (f *fake) read(name string, r *catalog.Reader) {
	f.calls, f.readers = append(f.calls, name), append(f.readers, r)
}

func (f *fake) took(name string, rq ops.Request) {
	f.calls = append(f.calls, name)
	if c, ok := rq.(*httpapi.Call); ok {
		read := c.Read
		f.writeRead = &read
	}
}

func (f *fake) Links(r *catalog.Reader, _ wait.Deadline, user owner.UserID) ([]share.Link, error) {
	f.read("links", r)
	f.user = user
	return nil, f.err
}

func (f *fake) Link(r *catalog.Reader, _ wait.Deadline, user owner.UserID, raw string) (share.Link, error) {
	f.read("link", r)
	f.user, f.raw = user, raw
	return share.Link{ID: linkID}, f.err
}

func (f *fake) Page(r *catalog.Reader, _ wait.Deadline, tok string, limit, offset int) (ops.Page, error) {
	f.read("page", r)
	f.tok, f.limit, f.offset = tok, limit, offset
	return ops.Page{Limit: 50}, f.err
}

func (f *fake) Thumbnail(r *catalog.Reader, _ wait.Deadline, tok, raw string, size pipeline.ThumbnailSize) (ops.Stream, error) {
	f.read("thumbnail", r)
	f.tok, f.raw, f.size = tok, raw, size
	return ops.Stream{}, f.err
}

func (f *fake) Web(r *catalog.Reader, _ ops.Streams, _ wait.Deadline, tok, raw string, kind ops.WebKind, v media.Variant) (ops.Web, error) {
	f.read("web", r)
	f.tok, f.raw, f.kind, f.variant = tok, raw, kind, v
	return f.web, f.err
}

func (f *fake) Original(r *catalog.Reader, _ wait.Deadline, tok, raw string) (ops.Stream, error) {
	f.read("original", r)
	f.tok, f.raw = tok, raw
	return ops.Stream{}, f.err
}

func (f *fake) WebVersion(r *catalog.Reader, _ wait.Deadline, tok, raw string) (ops.Stream, error) {
	f.read("web-version", r)
	f.tok, f.raw = tok, raw
	return ops.Stream{}, f.err
}

func (f *fake) ArchiveTargets(r *catalog.Reader, _ wait.Deadline, tok string, subset []string, version string) (ops.Download, error) {
	f.read("targets", r)
	f.tok, f.subset, f.version = tok, subset, version
	return ops.Download{Targets: f.targets}, f.err
}

// ArchiveEntry records the target, the deadline it was handed and the instant
// it was asked at, then moves the clock on by step: each target's reads take
// time.
func (f *fake) ArchiveEntry(r *catalog.Reader, _ ops.Streams, dl wait.Deadline, _ ops.Download, aid id.ID) (ops.Entry, bool) {
	f.read("entry", r)
	f.entries = append(f.entries, aid)
	f.deadlines = append(f.deadlines, dl.At())
	f.asked = append(f.asked, f.clk.Now())
	f.clk.Advance(f.step)
	return ops.Entry{}, !f.skip[aid]
}

func (f *fake) WriteArchive(_ ops.Streams, w io.Writer, _ []ops.Entry) {
	f.wrote++
	zw := zip.NewWriter(w)
	e, _ := zw.Create("a.txt")
	_, _ = e.Write([]byte("hello"))
	_ = zw.Close()
}

func (f *fake) Now() time.Time { return now }

func (f *fake) Create(rq ops.Request, user owner.UserID, _ owner.Scope, in ops.NewShare) (share.Link, string, error) {
	f.took("create", rq)
	f.user, f.created = user, in
	return share.Link{ID: linkID}, "raw-token", f.err
}

func (f *fake) Patch(rq ops.Request, user owner.UserID, raw string, e ops.Edit) (share.Link, error) {
	f.took("patch", rq)
	f.user, f.raw, f.edit = user, raw, e
	return share.Link{ID: linkID}, f.err
}

func (f *fake) Revoke(rq ops.Request, user owner.UserID, raw string) (share.Link, error) {
	f.took("revoke", rq)
	f.user, f.raw = user, raw
	return share.Link{ID: linkID}, f.err
}

func (f *fake) Delete(rq ops.Request, user owner.UserID, raw string) error {
	f.took("delete", rq)
	f.user, f.raw = user, raw
	return f.err
}

func (f *fake) Metadata(rq ops.Request, tok string) (ops.Shared, error) {
	f.took("metadata", rq)
	f.tok = tok
	return ops.Shared{Link: share.Link{Title: "t"}, Sharer: "Alice"}, f.err
}

func (f *fake) Unlock(rq ops.Request, client netip.Addr, tok, password string) (string, time.Time, error) {
	f.took("unlock", rq)
	f.tok, f.client, f.password = tok, client, password
	return "opened", now, f.err
}

// requestReader stands for the reader a Read operation's scope carries.
var requestReader = &catalog.Reader{}

func newHandler(t *testing.T, f *fake) nethttp.Handler {
	t.Helper()
	if f.clk == nil {
		f.clk = clock.NewFake(now)
	}
	tokens := map[string]httpapi.Principal{"admin": {User: admin, Admin: true}, "alice": {User: alice}}
	h, err := httpapi.Bind(httpapi.Config{
		Registrations: []httpapi.Registration{func(a *httpapi.API) { Register(a, f, f) }},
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
		Reader: requestReader, Clock: f.clk, IDs: &id.Sequence{}, Log: f.log,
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

// What is registered documents itself as the contract does.
func TestRegistrationIsTheContractsFragment(t *testing.T) {
	httpapitest.Fragment(t, func(a *httpapi.API) { Register(a, &fake{}, &fake{}) })
}

func TestRegistersTheFifteenOperations(t *testing.T) {
	api := httpapi.NewSpecAPI()
	Register(api, &fake{}, &fake{})
	if err := api.Err(); err != nil {
		t.Fatal(err)
	}
	const p = "/api/v1/public/shares/{token}"
	want := []string{
		"POST " + links, "GET " + links, "GET " + links + "/{id}", "PATCH " + links + "/{id}", "POST " + links + "/{id}/revoke", "DELETE " + links + "/{id}",
		"GET " + p, "POST " + p + "/unlock", "POST " + p + "/assets/list", "GET " + p + "/assets/{assetId}/thumbnail", "GET " + p + "/assets/{assetId}/web-video",
		"GET " + p + "/assets/{assetId}/web-audio", "GET " + p + "/assets/{assetId}/original", "GET " + p + "/assets/{assetId}/web-version",
		"POST " + p + "/download",
	}
	if got := api.Operations(); !slices.Equal(got, want) {
		t.Errorf("operations = %v, want %v", got, want)
	}
}

// route is one of the fifteen operations as a test sends it.
type route struct {
	method, path, body, call string
	read                     bool
}

var routes = []route{
	{"POST", links, `{"title":"t","source_kind":"asset_snapshot","asset_ids":["` + assetID.String() + `"]}`, "create", false},
	{"GET", links, "", "links", true},
	{"GET", links + "/" + linkID.String(), "", "link", true},
	{"PATCH", links + "/" + linkID.String(), `{"title":"u"}`, "patch", false},
	{"POST", links + "/" + linkID.String() + "/revoke", "", "revoke", false},
	{"DELETE", links + "/" + linkID.String(), "", "delete", false},
	{"GET", public, "", "metadata", false},
	{"POST", public + "/unlock", `{"password":"sesame"}`, "unlock", false},
	{"POST", public + "/assets/list", "", "page", true},
	{"GET", public + "/assets/" + assetID.String() + "/thumbnail", "", "thumbnail", true},
	{"GET", public + "/assets/" + assetID.String() + "/web-video", "", "web", true},
	{"GET", public + "/assets/" + assetID.String() + "/web-audio", "", "web", true},
	{"GET", public + "/assets/" + assetID.String() + "/original", "", "original", true},
	{"GET", public + "/assets/" + assetID.String() + "/web-version", "", "web-version", true},
	{"POST", public + "/download", "", "targets", true},
}

// Every operation is sent past its gate: each Read operation, every GET but the metadata
// (read-writes.tsv) and the public list and download, reads on the request's reader;
// each Write operation is handed a Call whose ReadScope is zero and reads
// nothing (DESIGN 9.3).
func TestEveryReadIsOnTheRequestsReaderAndEveryWriteHasNone(t *testing.T) {
	if len(routes) != 15 {
		t.Fatalf("%d routes", len(routes))
	}
	for _, r := range routes {
		f := &fake{web: ops.Web{Redirect: media.Original}, targets: []id.ID{assetID}}
		rec := do(newHandler(t, f), r.method, r.path, "alice", r.body)
		// A stream the fake answers is empty and fails its open: the route was
		// still reached, past its gate.
		if rec.Code == 401 || rec.Code == 403 || rec.Code == 400 || len(f.calls) == 0 || f.calls[0] != r.call {
			t.Errorf("%s %s: %d %v %s", r.method, r.path, rec.Code, f.calls, rec.Body)
			continue
		}
		if r.read {
			for _, rd := range f.readers {
				if rd != requestReader {
					t.Errorf("%s %s read on %p, want the request's reader", r.method, r.path, rd)
				}
			}
			if f.writeRead != nil {
				t.Errorf("%s %s wrote", r.method, r.path)
			}
		} else if f.writeRead == nil || *f.writeRead != (httpapi.ReadScope{}) || len(f.readers) != 0 {
			t.Errorf("%s %s: write operation handed %+v, read %v", r.method, r.path, f.writeRead, f.readers)
		}
	}
}

// The gates (sweep-share-links-roles, sweep-public-shares-roles): the owner's
// routes are 401 without a session before any operation runs; the public
// routes need none.
func TestGates(t *testing.T) {
	for _, r := range routes {
		f := &fake{web: ops.Web{Redirect: media.Original}, targets: []id.ID{assetID}}
		rec := do(newHandler(t, f), r.method, r.path, "", r.body)
		signed := strings.HasPrefix(r.path, links)
		switch {
		case signed && (rec.Code != 401 || len(f.calls) != 0):
			t.Errorf("%s %s anonymous: %d %v", r.method, r.path, rec.Code, f.calls)
		case !signed && (rec.Code == 401 || rec.Code == 403 || len(f.calls) == 0):
			t.Errorf("%s %s anonymous: %d %v", r.method, r.path, rec.Code, f.calls)
		}
	}
}

// The handlers pass what the request names: the caller, the raw id and the
// raw token, the thumbnail's size (medium by default), the page (zero when no
// body), the download's subset; and a link's answers carry no token but the
// create's.
func TestRoutesPassWhatTheRequestNames(t *testing.T) {
	f := &fake{}
	h := newHandler(t, f)
	rec := do(h, "POST", links, "admin", `{"title":"t","source_kind":"album","source_ref":"3","expires_in_days":7,"allow_download":true}`)
	if rec.Code != 200 || f.user != admin || f.created.SourceKind != "album" || *f.created.SourceRef != "3" || f.created.ExpiresInDays != 7 || !f.created.AllowDownload {
		t.Errorf("create = %d %+v", rec.Code, f.created)
	}
	var created map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created["token"] != "raw-token" || created["share_id"] != linkID.String() {
		t.Errorf("create body %s", rec.Body)
	}
	if rec := do(h, "GET", links+"/"+linkID.String(), "alice", ""); rec.Code != 200 || strings.Contains(rec.Body.String(), "token") || f.raw != linkID.String() || f.user != alice {
		t.Errorf("get = %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, "GET", links+"/not-a-uuid", "alice", ""); rec.Code != 200 || f.raw != "not-a-uuid" {
		t.Errorf("a raw id is the operation's to read: %d %q", rec.Code, f.raw)
	}
	ext := 30
	if rec := do(h, "PATCH", links+"/"+linkID.String(), "alice", `{"extend_days":30}`); rec.Code != 200 || f.edit.ExtendDays == nil || *f.edit.ExtendDays != ext || f.edit.Title != nil {
		t.Errorf("patch = %d %+v", rec.Code, f.edit)
	}
	rec = do(h, "DELETE", links+"/"+linkID.String(), "alice", "")
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"message":"Share link deleted"}` {
		t.Errorf("delete = %d %s", rec.Code, rec.Body)
	}
	rec = do(h, "GET", links, "alice", "")
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"items":[]}` {
		t.Errorf("an empty list = %d %s", rec.Code, rec.Body)
	}

	rec = do(h, "GET", public, "", "")
	if rec.Code != 200 || f.tok != token || rec.Header().Get("Cache-Control") != "private, max-age=0, no-store" {
		t.Errorf("metadata = %d %v", rec.Code, rec.Header())
	}
	rec = do(h, "POST", public+"/assets/list", "", "")
	if rec.Code != 200 || f.limit != 0 || f.offset != 0 || rec.Header().Get("Cache-Control") != "private, max-age=0, no-store" ||
		!strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Errorf("list without a body = %d %v %s", rec.Code, rec.Header(), rec.Body)
	}
	if rec := do(h, "POST", public+"/assets/list", "", `{"limit":20,"offset":40}`); rec.Code != 200 || f.limit != 20 || f.offset != 40 {
		t.Errorf("list = %d %d %d", rec.Code, f.limit, f.offset)
	}
	if rec := do(h, "POST", public+"/assets/list", "", `{"limit":201}`); rec.Code != 400 {
		t.Errorf("a limit past the contract's = %d", rec.Code)
	}
	for q, want := range map[string]pipeline.ThumbnailSize{"": pipeline.Medium, "?size=small": pipeline.Small, "?size=large": pipeline.Large} {
		f.size = ""
		if rec := do(h, "GET", public+"/assets/"+assetID.String()+"/thumbnail"+q, "", ""); rec.Code == 400 || f.size != want || f.raw != assetID.String() {
			t.Errorf("thumbnail%s = %d %q", q, rec.Code, f.size)
		}
	}
	f.calls = nil
	if rec := do(h, "GET", public+"/assets/"+assetID.String()+"/thumbnail?size=waveform", "", ""); rec.Code != 400 || len(f.calls) != 0 {
		t.Errorf("a size outside the enum = %d %v", rec.Code, f.calls)
	}
}

// A refusal of an operation is its row: the public routes' 404, 403 and the
// owner's 400 pass through as the operations made them.
func TestRefusalsPassThrough(t *testing.T) {
	for _, c := range []struct {
		err    error
		status int
	}{
		{problem.Refuse(problem.AboutNotFound, errors.New("x")), 404},
		{problem.Refuse(problem.AboutForbidden, errors.New("x")), 403},
		{problem.Refuse(problem.AboutBadRequest, errors.New("x")), 400},
		{problem.Refuse(problem.RepositoryBusy, errors.New("x")), 503},
		{errors.New("disk"), 500},
	} {
		for _, r := range routes {
			f := &fake{err: c.err, targets: []id.ID{assetID}}
			if rec := do(newHandler(t, f), r.method, r.path, "alice", r.body); rec.Code != c.status {
				t.Errorf("%s %s (%v) = %d, want %d", r.method, r.path, c.err, rec.Code, c.status)
			}
		}
	}
}

// Without a variant the web media is a 307 to the pinned URL, path-relative
// with the rest of the query, never cached; with one it is the file; a variant
// outside the enum is 400 before anything is read (legacy: public.go:262-273).
func TestWebRedirect(t *testing.T) {
	for _, c := range []struct {
		kind     string
		want     ops.WebKind
		to       media.Variant
		query    string
		location string
	}{
		{"web-video", ops.WebVideo, media.Web, "?x=1", "web-video?variant=web&x=1"},
		{"web-audio", ops.WebAudio, media.Original, "", "web-audio?variant=original"},
	} {
		f := &fake{web: ops.Web{Redirect: c.to}}
		rec := do(newHandler(t, f), "GET", public+"/assets/"+assetID.String()+"/"+c.kind+c.query, "", "")
		if rec.Code != 307 || rec.Header().Get("Location") != c.location || rec.Header().Get("Cache-Control") != "no-store" ||
			f.kind != c.want || f.variant != media.Unpinned || f.tok != token || f.raw != assetID.String() {
			t.Errorf("%s = %d %v kind %d variant %q", c.kind, rec.Code, rec.Header(), f.kind, f.variant)
		}
	}
	for q, want := range map[string]media.Variant{"?variant=web": media.Web, "?variant=original": media.Original} {
		f := &fake{}
		if rec := do(newHandler(t, f), "GET", public+"/assets/"+assetID.String()+"/web-video"+q, "", ""); rec.Code == 400 || rec.Code == 307 || f.variant != want {
			t.Errorf("%s = %d %q", q, rec.Code, f.variant)
		}
	}
	f := &fake{}
	if rec := do(newHandler(t, f), "GET", public+"/assets/"+assetID.String()+"/web-video?variant=hls", "", ""); rec.Code != 400 || len(f.calls) != 0 {
		t.Errorf("variant=hls = %d %v", rec.Code, f.calls)
	}
}

// The download: the grant's read and its refusal first, then one pre-check
// per target, the ones that are not ok left out, and none left 404 before
// the first byte (legacy: public.go:341-386).
func TestDownload(t *testing.T) {
	a, b, c := id.Nth(21), id.Nth(22), id.Nth(23)
	f := &fake{targets: []id.ID{a, b, c}, skip: map[id.ID]bool{b: true}}
	h := newHandler(t, f)
	rec := do(h, "POST", public+"/download", "", `{"asset_ids":["`+a.String()+`","nope"]}`)
	if rec.Code != 200 || f.wrote != 1 || !slices.Equal(f.subset, []string{a.String(), "nope"}) || !slices.Equal(f.entries, []id.ID{a, b, c}) {
		t.Fatalf("download = %d, wrote %d, subset %v, entries %v", rec.Code, f.wrote, f.subset, f.entries)
	}
	for name, want := range map[string]string{
		"Cache-Control": "no-store", "Content-Type": "application/zip",
		"Content-Disposition": `attachment; filename="lumilio-share-20260304-050607.zip"`,
	} {
		if got := rec.Header().Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len())); err != nil || len(zr.File) != 1 {
		t.Errorf("archive: %v", err)
	}
	f = &fake{targets: []id.ID{a, b}, skip: map[id.ID]bool{a: true, b: true}}
	if rec := do(newHandler(t, f), "POST", public+"/download", "", ""); rec.Code != 404 || f.wrote != 0 || len(f.entries) != 2 || f.subset != nil {
		t.Errorf("nothing downloadable = %d, wrote %d, entries %v", rec.Code, f.wrote, f.entries)
	}
	f = &fake{targets: nil}
	if rec := do(newHandler(t, f), "POST", public+"/download", "", `{"asset_ids":[]}`); rec.Code != 404 || f.wrote != 0 {
		t.Errorf("no targets = %d", rec.Code)
	}
	f = &fake{err: problem.Refuse(problem.AboutForbidden, errors.New("x")), targets: []id.ID{a}}
	if rec := do(newHandler(t, f), "POST", public+"/download", "", ""); rec.Code != 403 || len(f.entries) != 0 || f.wrote != 0 {
		t.Errorf("refused targets = %d, entries %v", rec.Code, f.entries)
	}
	// The version asked for reaches the operations; one outside the two is a
	// 400 before them.
	for _, v := range []string{"web", "original"} {
		f = &fake{targets: []id.ID{a}}
		if rec := do(newHandler(t, f), "POST", public+"/download", "", `{"version":"`+v+`"}`); rec.Code != 200 || f.version != v {
			t.Errorf("version %s = %d, handed %q", v, rec.Code, f.version)
		}
	}
	f = &fake{targets: []id.ID{a}}
	if rec := do(newHandler(t, f), "POST", public+"/download", "", `{"version":"thumbnail"}`); rec.Code != 400 || len(f.calls) != 0 {
		t.Errorf("unknown version = %d, calls %v", rec.Code, f.calls)
	}
}

// The download's pre-check is the handler's loop: one ArchiveEntry per
// target, in order, each under a ReadSnapshot made when its step starts, so a
// share of many Assets is not bounded by one budget (DESIGN 6.5, 9.5,
// amendment 531; legacy: public.go:372-381).
func TestDownloadChecksEachTargetUnderItsOwnReadSnapshot(t *testing.T) {
	targets := []id.ID{id.Nth(21), id.Nth(22), id.Nth(23)}
	f := &fake{targets: targets, step: 4 * time.Second}
	if rec := do(newHandler(t, f), "POST", public+"/download", "", ""); rec.Code != 200 || f.wrote != 1 {
		t.Fatalf("download = %d, wrote %d", rec.Code, f.wrote)
	}
	if !slices.Equal(f.entries, targets) || len(f.deadlines) != 3 {
		t.Fatalf("entries = %v, deadlines %v", f.entries, f.deadlines)
	}
	for i, at := range f.asked {
		if want := wait.ReadSnapshot.Start(clock.NewFake(at)).At(); !f.deadlines[i].Equal(want) {
			t.Errorf("target %d asked at %v has deadline %v, want its own ReadSnapshot %v", i, at, f.deadlines[i], want)
		}
	}
	if !f.deadlines[2].After(f.deadlines[0]) {
		t.Errorf("the third target's deadline %v is not later than the first's %v", f.deadlines[2], f.deadlines[0])
	}
}

// A link's password goes in with its creation and never comes out: the owner
// learns that there is one, and whoever opens the link gets a token for it.
func TestAPasswordGoesInAndOnlyATokenComesOut(t *testing.T) {
	var logs bytes.Buffer
	f := &fake{log: slog.New(slog.NewTextHandler(&logs, nil))}
	h := newHandler(t, f)
	rec := do(h, "POST", links, "alice", `{"title":"t","source_kind":"album","source_ref":"1","password":"sesame"}`)
	if rec.Code != 200 || f.created.Password != "sesame" || strings.Contains(rec.Body.String(), "sesame") {
		t.Errorf("create = %d %s with %q", rec.Code, rec.Body, f.created.Password)
	}
	if rec := do(h, "POST", links, "alice", `{"title":"t","source_kind":"album","source_ref":"1","password":"abcde"}`); rec.Code != 400 {
		t.Errorf("a password of five letters = %d", rec.Code)
	}
	// Nor does the log of a refused body hold it, whatever was wrong with it.
	for _, body := range []string{`{"source_kind":"album","password":"sesame"}`, `{"title":"t","source_kind":"album","password":"abcde"}`} {
		if rec := do(h, "POST", links, "alice", body); rec.Code != 400 {
			t.Errorf("%s = %d", body, rec.Code)
		}
	}
	if out := logs.String(); !strings.Contains(out, "body.password") || strings.Contains(out, "sesame") || strings.Contains(out, "abcde") {
		t.Errorf("log %s", out)
	}
	rec = do(h, "POST", public+"/unlock", "", `{"password":"sesame"}`)
	var got UnlockPublicShareResponseDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != 200 || got.Token != "opened" || !got.ExpiresAt.Equal(now) ||
		f.tok != token || f.password != "sesame" || rec.Header().Get("Cache-Control") != noStore {
		t.Errorf("unlock = %d %s, asked %q %q", rec.Code, rec.Body, f.tok, f.password)
	}
}
