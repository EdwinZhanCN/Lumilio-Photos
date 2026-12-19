package ops_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/media"
	"lumilio.dev/server/internal/media/ops"
	"lumilio.dev/server/internal/media/store"
	"lumilio.dev/server/internal/pipeline"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/repofs/repofstest"
	searchstore "lumilio.dev/server/internal/search/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// liveCatalog is the production adapter, ops.NewReadCatalog, over a real
// catalog through its real reader (amendment 533), so the cutover a handle
// carries is the one access.View read before the snapshot. afterRead runs
// once, right after the next Locate or Thumbnail returned: that read's rows
// and its stamp are older than whatever it commits. view, when set, changes
// the Repository row of every place the read returned (the row the handle
// open decides on); the copies, which the availability reads, stay as read.
type liveCatalog struct {
	live      ops.ReadCatalog
	afterRead func()
	view      func(storagestore.Repo) storagestore.Repo
}

func (c *liveCatalog) OwnerOf(r *catalog.Reader, dl wait.Deadline, aid id.ID) (owner.UserID, error) {
	return c.live.OwnerOf(r, dl, aid)
}

func (c *liveCatalog) Locate(r *catalog.Reader, st access.Stamper, dl wait.Deadline, sc owner.Scope, aid id.ID) (access.Stamped[store.Located], error) {
	got, err := c.live.Locate(r, st, dl, sc, aid)
	if c.view != nil {
		for i := range got.Value.Places {
			got.Value.Places[i].Repository = c.view(got.Value.Places[i].Repository)
		}
	}
	c.after()
	return got, err
}

func (c *liveCatalog) Thumbnail(r *catalog.Reader, st access.Stamper, dl wait.Deadline, sc owner.Scope, aid id.ID, size pipeline.ThumbnailSize) (access.Stamped[store.ThumbnailPlace], error) {
	got, err := c.live.Thumbnail(r, st, dl, sc, aid, size)
	if c.view != nil {
		got.Value.Repository = c.view(got.Value.Repository)
	}
	c.after()
	return got, err
}

func (c *liveCatalog) after() {
	if f := c.afterRead; f != nil {
		c.afterRead = nil
		f()
	}
}

// hookedAdmitter is the Coordinator as repofs admits handles through it, with
// a step that runs once before the next admission, and the refusals it gave.
type hookedAdmitter struct {
	coord   *access.Coordinator
	before  func()
	admits  int
	refused []error
}

func (h *hookedAdmitter) Admit(repo repofs.Repo) (func(), error) {
	h.admits++
	if f := h.before; f != nil {
		h.before = nil
		f()
	}
	release, err := h.coord.Admit(repo)
	if err != nil {
		h.refused = append(h.refused, err)
	}
	return release, err
}

// stamped is a Repository on disk with its row in a real catalog and, in it,
// alice's photo a.jpg (a JPEG, with a small thumbnail) and her video c.mov
// (with its web derivative), served by Reads whose handles a real
// access.Coordinator admits and whose places are read with that
// Coordinator's Stamper.
type stamped struct {
	t      *testing.T
	d      *catalogtest.DB
	fx     *repofstest.Fixture
	coord  *access.Coordinator
	admits *hookedAdmitter
	cat    *liveCatalog
	reads  *ops.Reads
	user   owner.UserID
	photo  id.ID
	clip   id.ID
}

func newStamped(t *testing.T) *stamped {
	t.Helper()
	coord := access.New(clock.NewFake(epoch))
	admits := &hookedAdmitter{coord: coord}
	fx := repofstest.New(t, "", "", func(e *repofs.Env) { e.Admit = admits })
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, receiptstore.Schema, assetstore.Schema, searchstore.Schema, pipelinestore.Schema)
	d.SetNow(epoch)
	user, err := catalogtest.Write(t, d, authstore.Users{}.Register(authstore.Registration{Username: "alice", PasswordHash: "h", UserHandle: []byte("handle-alice")}))
	if err != nil {
		t.Fatal(err)
	}
	loc, err := catalogtest.Write(t, d, storagestore.Locations{}.EnsureDefault(storagestore.NewLocation{ID: fx.Repo.Location, Name: "Default", Path: filepath.Dir(fx.Dir)}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtest.Write(t, d, storagestore.Repositories{}.CreatePrimary(storagestore.NewRepository{
		ID: fx.Repo.ID, Name: "primary", Path: fx.Dir, Location: loc.Location.ID,
		Rules: storage.VolumeRules{Case: "sensitive", Norm: "none"},
		Event: storage.RoleOnCreatePrimary, Role: storage.RolePrimary,
	})); err != nil {
		t.Fatal(err)
	}
	insert := func(name string, typ asset.Type) assetstoretest.Inserted {
		in, err := catalogtest.Write(t, d, bind(assetstoretest.Insert, assetstoretest.Fixture{Owner: user.User.ID, Repository: fx.Repo.ID, Name: name, Type: typ}))
		if err != nil {
			t.Fatal(err)
		}
		return in
	}
	artifact := func(fence id.ID, stage, name, data string) {
		p, err := repofs.ArtifactPath(repofs.ArtifactID{SourceFence: fence.String(), Stage: stage, PipelineVersion: pipeline.Version, Name: name})
		if err != nil {
			t.Fatal(err)
		}
		fx.Write(t, p.String(), data, 0o644)
	}
	photo, clip := insert("a.jpg", asset.Photo), insert("c.mov", asset.Video)
	fx.Write(t, "a.jpg", string(jpegOf(t, 8, 8)), 0o644)
	fx.Write(t, "c.mov", "clip", 0o644)
	if _, err := catalogtest.Write(t, d, pipelinestore.Thumbnails{}.Write(pipelinestore.Thumbnail{
		Asset: photo.Asset, Size: pipeline.Small, Fence: photo.Content, Version: pipeline.Version, Name: pipeline.Small.FileName(),
		MimeType: pipeline.Small.MimeType(), Repository: fx.Repo.ID,
	})); err != nil {
		t.Fatal(err)
	}
	artifact(photo.Content, "derivatives", pipeline.Small.FileName(), "thumb")
	artifact(clip.Content, "transcode", "web.mp4", "web video")

	cat := &liveCatalog{live: ops.NewReadCatalog()}
	reads := ops.NewReads(ops.ReadsConfig{Catalog: cat, Clock: clock.NewFake(epoch), Stamper: coord.Stamper()})
	return &stamped{t: t, d: d, fx: fx, coord: coord, admits: admits, cat: cat, reads: reads,
		user: user.User.ID, photo: photo.Asset, clip: clip.Asset}
}

// commitBarrier is a committed path or identity change of the Repository: a
// handle stamped before it is refused from now on (INV-52).
func (s *stamped) commitBarrier() {
	s.t.Helper()
	b := s.coord.Enter(s.fx.Repo.ID)
	defer b.Leave()
	if err := b.Commit(); err != nil {
		s.t.Fatal(err)
	}
}

func (s *stamped) req() ops.Request { return session(s.user) }

// serve serves a stream through httptest on the fixture's repofs.Reads.
func (s *stamped) serve(st ops.Stream) (*httptest.ResponseRecorder, error) {
	rec := httptest.NewRecorder()
	return rec, ops.Serve(s.fx.Reads, rec, httptest.NewRequest(http.MethodGet, "/x", nil), st)
}

// site is one handle-bearing site: it asks for its response under a fresh
// deadline and returns the refusal, nil when the answer is what the site
// serves when its handle is admitted.
type site struct {
	name string
	run  func(s *stamped) error
}

// served is the error of a served stream: its refusal, or one that says the
// answer was not the file.
func served(rec *httptest.ResponseRecorder, err error, body string) error {
	if err != nil {
		return err
	}
	if rec.Code != 200 || rec.Body.String() != body {
		return fmt.Errorf("served %d %q, want 200 %q", rec.Code, rec.Body, body)
	}
	return nil
}

var sites = []site{
	{"original", func(s *stamped) error {
		st, err := s.reads.Original(s.d.Reader(), dl, s.req(), s.photo)
		if err != nil {
			return err
		}
		rec, err := s.serve(st)
		if err == nil && rec.Code != 200 {
			return fmt.Errorf("original served %d", rec.Code)
		}
		return err
	}},
	{"thumbnail", func(s *stamped) error {
		st, err := s.reads.Thumbnail(s.d.Reader(), dl, s.req(), s.photo, pipeline.Small, "")
		if err != nil {
			return err
		}
		rec, err := s.serve(st)
		return served(rec, err, "thumb")
	}},
	{"web variant", func(s *stamped) error {
		w, err := s.reads.Web(s.d.Reader(), s.fx.Reads, dl, s.req(), s.clip, ops.WebVideo, media.Web)
		if err != nil {
			return err
		}
		rec, err := s.serve(w.Stream)
		return served(rec, err, "web video")
	}},
	{"unpinned web URL", func(s *stamped) error {
		w, err := s.reads.Web(s.d.Reader(), s.fx.Reads, dl, s.req(), s.clip, ops.WebVideo, media.Unpinned)
		if err == nil && w.Redirect != media.Web {
			return fmt.Errorf("redirect to %q, want the web variant", w.Redirect)
		}
		return err
	}},
	{"export", func(s *stamped) error {
		x, _ := media.ParseExport("png", 0, 0, 0, "")
		out, err := s.reads.Export(s.d.Reader(), s.fx.Reads, dl, s.req(), s.photo, x)
		if err == nil && out.MIME != "image/png" {
			return fmt.Errorf("exported %q", out.MIME)
		}
		return err
	}},
	{"archive entry", func(s *stamped) error {
		e, err := s.reads.ArchiveEntry(s.d.Reader(), dl, s.req(), s.photo.String())
		if err != nil {
			return err
		}
		refused := len(s.admits.refused)
		var buf bytes.Buffer
		s.reads.WriteArchive(s.fx.Reads, &buf, []ops.Entry{e})
		zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
		if err != nil {
			return err
		}
		if len(zr.File) == 1 && zr.File[0].Name == "a.jpg" {
			return nil
		}
		// The response has begun: the entry's handle refusal is the answer.
		if len(s.admits.refused) > refused {
			return errors.Join(s.admits.refused[refused:]...)
		}
		return fmt.Errorf("archive holds %d entries", len(zr.File))
	}},
}

// Each handle-bearing site makes its handle from a row and the cutover of the
// access.View that read that row (DESIGN 11, amendment 530). After a barrier
// committed on the Repository the read is stamped at or above the commit, so
// the handle is admitted. A handle that carried the zero Cutover, or the
// stamp of another read, would be refused busy for good.
func TestEachHandleSiteAfterACommittedBarrierIsAdmitted(t *testing.T) {
	for _, c := range sites {
		t.Run(c.name, func(t *testing.T) {
			s := newStamped(t)
			s.commitBarrier()
			if err := c.run(s); err != nil {
				t.Fatalf("after a committed barrier: %v", err)
			}
			if len(s.admits.refused) != 0 {
				t.Errorf("refused admissions: %v", s.admits.refused)
			}
		})
	}
}

// A barrier that commits after the catalog read and before the handle is
// admitted refuses that handle busy: the row may name the old path (INV-52).
// The site answers repository/busy (503). The next request reads the row again,
// with a fresh stamp, and is served.
func TestEachHandleSiteStampedBeforeACommitIsRefusedBusy(t *testing.T) {
	arms := []struct {
		name string
		arm  func(s *stamped)
	}{
		{"committed right after the read", func(s *stamped) { s.cat.afterRead = s.commitBarrier }},
		{"committed right before the admission", func(s *stamped) { s.admits.before = s.commitBarrier }},
	}
	for _, c := range sites {
		for _, a := range arms {
			t.Run(c.name+", "+a.name, func(t *testing.T) {
				s := newStamped(t)
				a.arm(s)
				err := c.run(s)
				if !errors.Is(err, repofs.ErrBusy) {
					t.Fatalf("stamped before the commit: %v", err)
				}
				if c.name != "archive entry" && answer(t, err) != 503 {
					t.Errorf("answer %d, want 503", answer(t, err))
				}
				if err := c.run(s); err != nil {
					t.Fatalf("the next request, stamped after the commit: %v", err)
				}
			})
		}
	}
}

// answer is the HTTP status a site's error is answered with: a refusal's row,
// 500 for any other error, 200 for none.
func answer(t *testing.T, err error) int {
	t.Helper()
	if err == nil {
		return 200
	}
	var r problem.Refusal
	if !errors.As(err, &r) {
		return 500
	}
	row, ok := problem.Lookup(r.Code)
	if !ok {
		t.Fatalf("no row for %v", err)
	}
	return row.Status
}

// The handle's reachability is the row's, decided by repofs after the barrier
// admitted the handle, as the old OpenContext did (DESIGN 11, amendment 529;
// repository-reachability handle-open; legacy: storage/repository_fs.go:
// 124-139, :176-185). A barrier on the Repository wins over every row: the
// admission refuses first, so the answer is busy, an offline row's too. A row
// in maintenance is busy; any other state that is not active, and a row read
// as "", is offline. Each route answers offline as its old handler did
// (amendment 529's table of callers; legacy: assetmedia.go:239-250, :297-305,
// :369-381, :458-462): asset/offline for the original and the web media, the
// untyped 409 for the export, an internal error (500) for the thumbnail. The
// archive's entries are opened after the response began, so it has no
// answer here.
func TestEachRouteAnswersTheHandleOpensReachability(t *testing.T) {
	offline := map[string]int{"original": 409, "web variant": 409, "unpinned web URL": 409, "export": 409, "thumbnail": 500}
	offlineCode := map[string]problem.Code{"original": problem.AssetOffline, "web variant": problem.AssetOffline,
		"unpinned web URL": problem.AssetOffline, "export": problem.AboutConflict}
	for _, c := range sites {
		if c.name == "archive entry" {
			continue
		}
		for _, row := range []storage.ReachState{storage.ReachActive, storage.ReachMaintenance, storage.ReachOffline,
			storage.ReachIdentityError, storage.ReachRecoveryRequired, ""} {
			for _, barrier := range []bool{false, true} {
				name := c.name + ", " + string(row)
				if row == "" {
					name += "no row"
				}
				if barrier {
					name += " under a barrier"
				}
				t.Run(name, func(t *testing.T) {
					s := newStamped(t)
					s.cat.view = func(r storagestore.Repo) storagestore.Repo {
						r.Reachability = row
						return r
					}
					if barrier {
						b := s.coord.Enter(s.fx.Repo.ID)
						defer b.Leave()
					}
					err := c.run(s)
					switch {
					case barrier || row == storage.ReachMaintenance:
						if !errors.Is(err, repofs.ErrBusy) || errors.Is(err, repofs.ErrOffline) || answer(t, err) != 503 {
							t.Errorf("want busy (503): %v", err)
						}
					case row == storage.ReachActive:
						if err != nil {
							t.Errorf("want served: %v", err)
						}
					default:
						want := "reachability=" + string(row)
						if row == "" {
							want = "no repository row"
						}
						if !errors.Is(err, repofs.ErrOffline) || !strings.Contains(err.Error(), repofs.ErrOffline.Error()+": "+want) ||
							answer(t, err) != offline[c.name] {
							t.Errorf("want the open's offline (%d): %v (%d)", offline[c.name], err, answer(t, err))
						}
						var r problem.Refusal
						if code := offlineCode[c.name]; code != "" && (!errors.As(err, &r) || r.Code != code) {
							t.Errorf("want %q: %v", code, err)
						}
					}
					if barrier && s.admits.admits == 0 {
						t.Error("the barrier's refusal was decided before the admission")
					}
				})
			}
		}
	}
}

// The reachability a thumbnail's and an export's handle carries is the stored
// column the production adapter read (amendment 529): neither asks the
// availability, so a reconcile that writes the row offline is the handle
// open's refusal, and once the row is active again both are served.
func TestThumbnailAndExportCarryTheStoredReachability(t *testing.T) {
	for _, c := range sites {
		if c.name != "thumbnail" && c.name != "export" {
			continue
		}
		t.Run(c.name, func(t *testing.T) {
			s := newStamped(t)
			reconcile := func(seen storagestore.Seen) {
				if _, err := catalogtest.Write(t, s.d, storagestore.Repositories{}.Reconcile(s.fx.Repo.ID, seen, false)); err != nil {
					t.Fatal(err)
				}
			}
			reconcile(storagestore.SeenAbsent)
			if err := c.run(s); err == nil || !strings.Contains(err.Error(), repofs.ErrOffline.Error()+": reachability=offline") {
				t.Fatalf("want the open's offline: %v", err)
			}
			reconcile(storagestore.SeenPresentValid)
			if err := c.run(s); err != nil {
				t.Errorf("active again: %v", err)
			}
		})
	}
}

// bind is a fixture function of a transaction with its value: this test names
// no transaction and writes no body (rule tx-capability).
func bind[Tx, V, R any](f func(Tx, V) (R, error), v V) func(Tx) (R, error) {
	return func(tx Tx) (R, error) { return f(tx, v) }
}
