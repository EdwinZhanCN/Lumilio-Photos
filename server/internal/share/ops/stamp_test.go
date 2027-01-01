package ops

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
	mediastore "lumilio.dev/server/internal/media/store"
	"lumilio.dev/server/internal/pipeline"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/repofs/repofstest"
	searchstore "lumilio.dev/server/internal/search/store"
	"lumilio.dev/server/internal/share"
	"lumilio.dev/server/internal/share/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// stampCatalog is the production adapter, NewReadCatalog, over a real catalog
// through its real reader (amendment 533), so the cutover a handle carries is
// the one access.View read before the snapshot. afterRead runs once, right
// after the next Locate or Thumbnail returned: that read's rows and its stamp
// are older than whatever it commits. view, when set, changes the Repository
// row of every place the read returned (the row the handle open decides on);
// edit, when set, changes the Located a Locate returned.
type stampCatalog struct {
	ReadCatalog
	afterRead func()
	view      func(storagestore.Repo) storagestore.Repo
	edit      func(*mediastore.Located)
}

// also adds a change of the Located a Locate returns after the edit already set.
func (c *stampCatalog) also(f func(*mediastore.Located)) {
	prev := c.edit
	c.edit = func(l *mediastore.Located) {
		if prev != nil {
			prev(l)
		}
		f(l)
	}
}

func (c *stampCatalog) Locate(r *catalog.Reader, st access.Stamper, dl wait.Deadline, g store.Grant, aid id.ID) (access.Stamped[mediastore.Located], error) {
	got, err := c.ReadCatalog.Locate(r, st, dl, g, aid)
	if c.view != nil {
		for i := range got.Value.Places {
			got.Value.Places[i].Repository = c.view(got.Value.Places[i].Repository)
		}
	}
	if c.edit != nil {
		c.edit(&got.Value)
	}
	c.after()
	return got, err
}

func (c *stampCatalog) Thumbnail(r *catalog.Reader, st access.Stamper, dl wait.Deadline, g store.Grant, aid id.ID, size pipeline.ThumbnailSize) (access.Stamped[mediastore.ThumbnailPlace], error) {
	got, err := c.ReadCatalog.Thumbnail(r, st, dl, g, aid, size)
	if c.view != nil {
		got.Value.Repository = c.view(got.Value.Repository)
	}
	c.after()
	return got, err
}

func (c *stampCatalog) after() {
	if f := c.afterRead; f != nil {
		c.afterRead = nil
		f()
	}
}

// hookedAdmitter is the Coordinator as repofs admits handles through it, with
// a step that runs once before the next admission, the admissions asked for,
// the releases, and the refusals it gave.
type hookedAdmitter struct {
	coord    *access.Coordinator
	before   func()
	admits   int
	released int
	refused  []error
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
		return release, err
	}
	return func() {
		h.released++
		release()
	}, nil
}

const shareToken = "the-token"

// stampWorld is a Repository on disk with its row in a real catalog and, in it,
// alice's photo a.jpg (with a small and a large thumbnail) and her video c.mov
// (with its web derivative), named by one share link of hers that allows downloads and
// originals, served by Reads whose handles a real access.Coordinator admits
// and whose places are read with that Coordinator's Stamper.
type stampWorld struct {
	t      *testing.T
	d      *catalogtest.DB
	fx     *repofstest.Fixture
	coord  *access.Coordinator
	admits *hookedAdmitter
	cat    *stampCatalog
	reads  *Reads
	photo  id.ID
	clip   id.ID
	// content is the clip's content: the source fence of its web derivative.
	content id.ID
	// photoContent is the photo's content: the source fence of its thumbnails.
	photoContent id.ID
	// song is the audio d.mp3 (with its web derivative) of a world made with
	// stampLink.audio; zero otherwise.
	song id.ID
}

// stampLink is the share link of a stampWorld: its two flags, and whether it
// also names an audio.
type stampLink struct {
	allowDownload, includeOriginals, audio bool
}

func newStamped(t *testing.T) *stampWorld {
	t.Helper()
	return newStampedWith(t, stampLink{allowDownload: true, includeOriginals: true})
}

func newStampedWith(t *testing.T, sl stampLink) *stampWorld {
	t.Helper()
	coord := access.New(clock.NewFake(epoch))
	admits := &hookedAdmitter{coord: coord}
	fx := repofstest.New(t, "", "", func(e *repofs.Env) { e.Admit = admits })
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, receiptstore.Schema, assetstore.Schema, searchstore.Schema, pipelinestore.Schema, store.Schema)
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
	fx.Write(t, "a.jpg", "photo", 0o644)
	fx.Write(t, "c.mov", "clip", 0o644)
	if _, err := catalogtest.Write(t, d, pipelinestore.Thumbnails{}.Write(pipelinestore.Thumbnail{
		Asset: photo.Asset, Size: pipeline.Small, Fence: photo.Content, Version: pipeline.Version, Name: pipeline.Small.FileName(),
		MimeType: pipeline.Small.MimeType(), Repository: fx.Repo.ID,
	})); err != nil {
		t.Fatal(err)
	}
	artifact(photo.Content, derivativesStage, pipeline.Small.FileName(), "thumb")
	if _, err := catalogtest.Write(t, d, pipelinestore.Thumbnails{}.Write(pipelinestore.Thumbnail{
		Asset: photo.Asset, Size: pipeline.Large, Fence: photo.Content, Version: pipeline.Version, Name: pipeline.Large.FileName(),
		MimeType: pipeline.Large.MimeType(), Repository: fx.Repo.ID,
	})); err != nil {
		t.Fatal(err)
	}
	artifact(photo.Content, derivativesStage, pipeline.Large.FileName(), "large thumb")
	artifact(clip.Content, transcodeStage, "web.mp4", "web video")
	assets := []id.ID{photo.Asset, clip.Asset}
	var song id.ID
	if sl.audio {
		in := insert("d.mp3", asset.Audio)
		fx.Write(t, "d.mp3", "song", 0o644)
		artifact(in.Content, transcodeStage, "web.mp3", "web audio")
		song, assets = in.Asset, append(assets, in.Asset)
	}
	if _, err := catalogtest.Write(t, d, store.Links{}.Create(owner.Of(user.User.ID), store.NewLink{
		TokenHash: testKeys.hash(shareToken), TokenSeed: []byte("seed"), Title: "t", SourceKind: share.SourceAssetSnapshot,
		AssetIDs: assets, AllowDownload: sl.allowDownload, IncludeOriginals: sl.includeOriginals,
	})); err != nil {
		t.Fatal(err)
	}
	cat := &stampCatalog{ReadCatalog: NewReadCatalog()}
	reads := NewReads(ReadsConfig{Catalog: cat, Clock: clock.NewFake(epoch), Keys: testKeys, Stamper: coord.Stamper()})
	return &stampWorld{t: t, d: d, fx: fx, coord: coord, admits: admits, cat: cat, reads: reads, photo: photo.Asset, clip: clip.Asset, content: clip.Content,
		photoContent: photo.Content, song: song}
}

// commitBarrier is a committed path or identity change of the Repository: a
// handle stamped before it is refused from now on (INV-52).
func (s *stampWorld) commitBarrier() {
	s.t.Helper()
	b := s.coord.Enter(s.fx.Repo.ID)
	defer b.Leave()
	if err := b.Commit(); err != nil {
		s.t.Fatal(err)
	}
}

// serve serves a stream through httptest on the fixture's repofs.Reads.
func (s *stampWorld) serve(st Stream) (*httptest.ResponseRecorder, error) {
	rec := httptest.NewRecorder()
	return rec, Serve(s.fx.Reads, rec, httptest.NewRequest(http.MethodGet, "/x", nil), st)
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

// errLeftOut is an archive target the pre-check left out.
var errLeftOut = errors.New("the target was left out of the archive")

// site is one handle-bearing site: it asks for its response under a fresh
// deadline and returns the refusal, nil when the answer is what the site
// serves when its handle is admitted.
type site struct {
	name string
	run  func(s *stampWorld) error
}

var sites = []site{
	{"original", func(s *stampWorld) error {
		st, err := s.reads.Original(s.d.Reader(), dl, shareToken, s.photo.String())
		if err != nil {
			return err
		}
		rec, err := s.serve(st)
		return served(rec, err, "photo")
	}},
	{"thumbnail", func(s *stampWorld) error {
		st, err := s.reads.Thumbnail(s.d.Reader(), dl, shareToken, s.photo.String(), pipeline.Small)
		if err != nil {
			return err
		}
		rec, err := s.serve(st)
		return served(rec, err, "thumb")
	}},
	{"web variant", func(s *stampWorld) error {
		w, err := s.reads.Web(s.d.Reader(), s.fx.Reads, dl, shareToken, s.clip.String(), WebVideo, media.Web)
		if err != nil {
			return err
		}
		rec, err := s.serve(w.Stream)
		return served(rec, err, "web video")
	}},
	{"original variant", func(s *stampWorld) error {
		w, err := s.reads.Web(s.d.Reader(), s.fx.Reads, dl, shareToken, s.clip.String(), WebVideo, media.Original)
		if err != nil {
			return err
		}
		rec, err := s.serve(w.Stream)
		return served(rec, err, "clip")
	}},
	{"unpinned web URL", func(s *stampWorld) error {
		w, err := s.reads.Web(s.d.Reader(), s.fx.Reads, dl, shareToken, s.clip.String(), WebVideo, media.Unpinned)
		if err == nil && w.Redirect != media.Web {
			return fmt.Errorf("redirect to %q, want the web variant", w.Redirect)
		}
		return err
	}},
	{"archive entry", func(s *stampWorld) error {
		d, err := s.reads.ArchiveTargets(s.d.Reader(), dl, shareToken, []string{s.photo.String()}, "")
		if err != nil {
			return err
		}
		refused := len(s.admits.refused)
		e, ok := s.reads.ArchiveEntry(s.d.Reader(), s.fx.Reads, dl, d, s.photo)
		if !ok {
			return errors.Join(append([]error{errLeftOut}, s.admits.refused[refused:]...)...)
		}
		var buf bytes.Buffer
		s.reads.WriteArchive(s.fx.Reads, &buf, []Entry{e})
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
			if len(s.admits.refused) != 0 || s.admits.admits == 0 {
				t.Errorf("admissions %d, refused: %v", s.admits.admits, s.admits.refused)
			}
		})
	}
}

// A barrier that commits after the catalog read and before the handle is
// admitted refuses that handle busy: the row may name the old path (INV-52).
// The site answers repository/busy (503), and the archive leaves the target
// out. The next request reads the row again, with a fresh stamp, and is served.
func TestEachHandleSiteStampedBeforeACommitIsRefusedBusy(t *testing.T) {
	arms := []struct {
		name string
		arm  func(s *stampWorld)
	}{
		{"committed right after the read", func(s *stampWorld) { s.cat.afterRead = s.commitBarrier }},
		{"committed right before the admission", func(s *stampWorld) { s.admits.before = s.commitBarrier }},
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

// The handle's reachability is the row's, decided by repofs after the barrier
// admitted the handle, as the old OpenContext did (DESIGN 11, amendment 529;
// repository-reachability handle-open; legacy: storage/repository_fs.go:
// 124-139, :176-185). A barrier on the Repository wins over every row: the
// admission refuses first, so the answer is busy, an offline row's too. A row
// in maintenance is busy; any other state that is not active, and a row read
// as "", is offline. Each route answers offline as its old handler answered
// the open's failure (DESIGN 11's table of repofs.ErrOffline's callers):
// not found for the thumbnail (legacy: public.go:208-210), asset/offline for
// the web media (public.go:251-252), and for the original the error as it is,
// an internal error (public.go:316-321 maps only fs.ErrNotExist). The archive
// leaves the target out whatever the refusal (public.go:376-379).
func TestEachRouteAnswersTheHandleOpensReachability(t *testing.T) {
	offline := map[string]int{"original": 500, "thumbnail": 404, "web variant": 409, "original variant": 409, "unpinned web URL": 409}
	offlineCode := map[string]problem.Code{"thumbnail": problem.AboutNotFound, "web variant": problem.AssetOffline,
		"original variant": problem.AssetOffline, "unpinned web URL": problem.AssetOffline}
	for _, c := range sites {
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
					case c.name == "archive entry":
						if row == storage.ReachActive && !barrier {
							if err != nil {
								t.Errorf("want written: %v", err)
							}
						} else if !errors.Is(err, errLeftOut) {
							t.Errorf("want the target left out: %v", err)
						}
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

// The reachability a handle carries is the stored column the production
// adapter read (amendment 529): a reconcile that writes the row offline is the
// handle open's refusal, and once the row is active again the site is served.
func TestTheOriginalAndTheThumbnailCarryTheStoredReachability(t *testing.T) {
	for _, c := range sites {
		if c.name != "thumbnail" && c.name != "original" {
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

// The web media take one admitted handle per response (amendment 528): the
// web variant and the unpinned URL open the original and then the derivative
// under it, the original variant opens the original alone; and with no
// content, the original is opened under its one handle before the web
// variant is not found and the unpinned URL redirects to the original
// (legacy: assetfiles.go:63-90). Every handle is released.
func TestEachWebResponseTakesOneHandle(t *testing.T) {
	for _, c := range []struct {
		name     string
		variant  media.Variant
		content  bool
		redirect media.Variant
		body     string
		status   int
	}{
		{"web variant", media.Web, true, media.Unpinned, "web video", 200},
		{"original variant", media.Original, true, media.Unpinned, "clip", 200},
		{"unpinned web URL", media.Unpinned, true, media.Web, "", 0},
		{"web variant, no content", media.Web, false, media.Unpinned, "", 404},
		{"unpinned web URL, no content", media.Unpinned, false, media.Original, "", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newStamped(t)
			if !c.content {
				s.cat.edit = func(l *mediastore.Located) { l.Content = id.ID{} }
			}
			w, err := s.reads.Web(s.d.Reader(), s.fx.Reads, dl, shareToken, s.clip.String(), WebVideo, c.variant)
			switch {
			case c.status == 404:
				if answer(t, err) != 404 {
					t.Errorf("want not found: %v", err)
				}
			case err != nil:
				t.Fatal(err)
			case c.status == 0:
				if w.Redirect != c.redirect {
					t.Errorf("redirect %q, want %q", w.Redirect, c.redirect)
				}
			default:
				rec, err := s.serve(w.Stream)
				if err := served(rec, err, c.body); err != nil {
					t.Error(err)
				}
			}
			if s.admits.admits != 1 || s.admits.released != 1 {
				t.Errorf("admitted %d handles, released %d, want one", s.admits.admits, s.admits.released)
			}
		})
	}
}

// bind is a fixture function of a transaction with its value: this test names
// no transaction and writes no body (rule tx-capability).
func bind[Tx, V, R any](f func(Tx, V) (R, error), v V) func(Tx) (R, error) {
	return func(tx Tx) (R, error) { return f(tx, v) }
}
