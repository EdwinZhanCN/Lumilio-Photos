package ops_test

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/auth"
	authops "lumilio.dev/server/internal/auth/ops"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/media/ops"
	"lumilio.dev/server/internal/media/store"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/repofs/repofstest"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

var epoch = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

const alice, bob, admin = owner.UserID(2), owner.UserID(3), owner.UserID(1)

// fakeCatalog answers what a test sets and records the scopes it was asked in.
type fakeCatalog struct {
	owners  map[id.ID]owner.UserID
	located map[id.ID]store.Located
	thumbs  map[id.ID]store.ThumbnailPlace
	scopes  []owner.Scope
	readers []*catalog.Reader
}

func (f *fakeCatalog) OwnerOf(r *catalog.Reader, _ wait.Deadline, aid id.ID) (owner.UserID, error) {
	f.readers = append(f.readers, r)
	o, ok := f.owners[aid]
	if !ok {
		return 0, assetstore.ErrNotFound
	}
	return o, nil
}

func (f *fakeCatalog) Locate(_ *catalog.Reader, _ access.Stamper, _ wait.Deadline, sc owner.Scope, aid id.ID) (access.Stamped[store.Located], error) {
	f.scopes = append(f.scopes, sc)
	l, ok := f.located[aid]
	if !ok {
		return access.Stamped[store.Located]{}, store.ErrNoAsset
	}
	return access.Stamped[store.Located]{Value: l}, nil
}

func (f *fakeCatalog) Thumbnail(_ *catalog.Reader, _ access.Stamper, _ wait.Deadline, sc owner.Scope, aid id.ID, size pipeline.ThumbnailSize) (access.Stamped[store.ThumbnailPlace], error) {
	f.scopes = append(f.scopes, sc)
	t, ok := f.thumbs[aid]
	if !ok || t.Size != size {
		return access.Stamped[store.ThumbnailPlace]{}, store.ErrNoThumbnail
	}
	return access.Stamped[store.ThumbnailPlace]{Value: t}, nil
}

// world is one Repository on disk, a fake catalog over it, and the operations.
type world struct {
	t       *testing.T
	fix     *repofstest.Fixture
	cat     *fakeCatalog
	reads   *ops.Reads
	row     storagestore.Repo
	next    uint64
	admit   *admitter
	tokens  map[string]authops.MediaClaims
	checked []string
	// tokenErr, when set, is every check's failure; tokenReaders are the
	// readers the check was handed.
	tokenErr     error
	tokenReaders []*catalog.Reader
}

func newWorld(t *testing.T) *world {
	t.Helper()
	fix := repofstest.New(t, "", "")
	w := &world{t: t, fix: fix, next: 100, admit: &admitter{}, tokens: map[string]authops.MediaClaims{}}
	w.cat = &fakeCatalog{owners: map[id.ID]owner.UserID{}, located: map[id.ID]store.Located{}, thumbs: map[id.ID]store.ThumbnailPlace{}}
	w.row = storagestore.Repo{Repository: storage.Repository{
		ID: fix.Repo.ID, Name: "primary", Location: fix.Repo.Location, Path: fix.Dir, Reachability: storage.ReachActive,
		Rules: storage.VolumeRules{Case: "sensitive", Norm: "none"},
	}}
	w.reads = ops.NewReads(ops.ReadsConfig{
		Catalog: w.cat, Clock: clock.NewFake(epoch),
		MediaToken: func(r *catalog.Reader, _ wait.Deadline, token string) (authops.MediaClaims, error) {
			w.checked = append(w.checked, token)
			w.tokenReaders = append(w.tokenReaders, r)
			if w.tokenErr != nil {
				return authops.MediaClaims{}, w.tokenErr
			}
			c, ok := w.tokens[token]
			if !ok {
				return authops.MediaClaims{}, auth.ErrInvalidToken
			}
			return c, nil
		},
	})
	return w
}

var dl = wait.ReadSnapshot.Start(clock.NewFake(epoch))

// add makes an Asset of the owner, its file at path with data, and returns it.
func (w *world) add(user owner.UserID, typ asset.Type, path, mime, name string, data []byte) id.ID {
	w.t.Helper()
	w.next++
	aid, content := id.Nth(w.next), id.Nth(w.next+5000)
	w.fix.Write(w.t, path, string(data), 0o644)
	w.cat.owners[aid] = user
	w.cat.located[aid] = store.Located{
		Asset: aid, Type: typ, MimeType: mime, OriginalFilename: name, Content: content, Lifecycle: asset.LifecycleActive,
		Copies: []store.Copy{{Repository: w.row.ID, Reach: storage.ReachActive, Found: true}},
		Places: []store.Place{{Path: path, RepositoryID: w.row.ID, Found: true, Repository: w.row}},
	}
	return aid
}

func (w *world) with(aid id.ID, f func(l *store.Located)) {
	l := w.cat.located[aid]
	f(&l)
	w.cat.located[aid] = l
}

func (w *world) put(rel string, data []byte) {
	w.t.Helper()
	w.fix.Write(w.t, rel, string(data), 0o644)
}

// artifact puts a file at the artifact path an identity names.
func (w *world) artifact(fence id.ID, stage, name string, data []byte) {
	w.t.Helper()
	p, err := repofs.ArtifactPath(repofs.ArtifactID{SourceFence: fence.String(), Stage: stage, PipelineVersion: pipeline.Version, Name: name})
	if err != nil {
		w.t.Fatal(err)
	}
	w.put(p.String(), data)
}

func session(user owner.UserID) ops.Request {
	return ops.Request{Caller: asset.Caller{Signed: true, User: user}}
}

func administrator() ops.Request {
	return ops.Request{Caller: asset.Caller{Signed: true, User: admin, Admin: true}}
}

// refusal is the code of the Refusal an error is, "" for nil.
func refusal(t *testing.T, err error) problem.Code {
	t.Helper()
	if err == nil {
		return ""
	}
	var r problem.Refusal
	if !errors.As(err, &r) {
		t.Fatalf("%v is not a refusal", err)
	}
	return r.Code
}

// serve serves a stream through httptest, as the route does.
func (w *world) serve(st ops.Stream, method string, header map[string]string) *httptest.ResponseRecorder {
	w.t.Helper()
	rec, err := w.try(st, method, header)
	if err != nil {
		w.t.Fatalf("serve: %v", err)
	}
	return rec
}

// try serves a stream through httptest and returns the refusal of its open.
func (w *world) try(st ops.Stream, method string, header map[string]string) (*httptest.ResponseRecorder, error) {
	w.t.Helper()
	req := httptest.NewRequest(method, "/x", nil)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	err := ops.Serve(w.streams(), rec, req, st)
	return rec, err
}

// streams is the request's repofs.Reads: the fixture's tree behind the
// counting admitter of the test.
func (w *world) streams() repofs.Reads { return repofs.NewReads(repofs.Env{Admit: w.admit}) }

// original asks for an original and serves it: the refusal of either.
func (w *world) original(req ops.Request, aid id.ID) (*httptest.ResponseRecorder, error) {
	w.t.Helper()
	st, err := w.reads.Original(nil, dl, req, aid)
	if err != nil {
		return nil, err
	}
	return w.try(st, http.MethodGet, nil)
}

// archive is the download's pre-check as the handler runs it: one
// ArchiveEntry per id, in order, the first error the answer (amendment 531).
func (w *world) archive(req ops.Request, raws []string) ([]ops.Entry, error) {
	w.t.Helper()
	entries := make([]ops.Entry, 0, len(raws))
	for _, raw := range raws {
		e, err := w.reads.ArchiveEntry(nil, dl, req, raw)
		if err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, nil
}

// admitter counts the handles admitted, and refuses busy every admission
// after the first `open` (a barrier entered once that many handles were
// admitted; 0 is no barrier).
type admitter struct {
	admitted []id.ID
	released int
	open     int
}

func (a *admitter) Admit(repo repofs.Repo) (func(), error) {
	if a.open > 0 && len(a.admitted) >= a.open {
		return nil, repofs.ErrBusy
	}
	a.admitted = append(a.admitted, repo.ID)
	return func() { a.released++ }, nil
}

func jpegOf(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			img.Set(x, y, color.RGBA{R: uint8(x * 4), G: uint8(y * 4), B: 90, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func asRefusal(err error, r *problem.Refusal) bool { return errors.As(err, r) }
