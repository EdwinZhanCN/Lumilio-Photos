package ops

import (
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/media"
	mediastore "lumilio.dev/server/internal/media/store"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/repofstest"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// webFile is the state of the clip's web derivative at one place.
type webFile uint8

const (
	webPresent webFile = iota
	// webAbsent: no file at the derivative's path (fs.ErrNotExist).
	webAbsent
	// webBroken: the open fails with an error that is not fs.ErrNotExist: the
	// path is a link that leaves the Repository, which the root refuses (as the
	// old OpenPrivate's root.Open refused it).
	webBroken
)

// derivative is the clip's web derivative, as a path of the tree at dir.
func (s *stampWorld) derivative(dir string) string {
	s.t.Helper()
	p, err := repofs.ArtifactPath(repofs.ArtifactID{SourceFence: s.content.String(), Stage: transcodeStage, PipelineVersion: pipeline.Version, Name: "web.mp4"})
	if err != nil {
		s.t.Fatal(err)
	}
	return filepath.Join(dir, filepath.FromSlash(p.String()))
}

// setWeb puts the clip's web derivative in the tree at dir in state w, with
// data when present.
func (s *stampWorld) setWeb(dir string, w webFile, data string) {
	s.t.Helper()
	p := s.derivative(dir)
	if err := os.RemoveAll(p); err != nil {
		s.t.Fatal(err)
	}
	switch w {
	case webPresent:
		writeFile(s.t, p, data)
	case webAbsent:
	case webBroken:
		outside := filepath.Join(s.t.TempDir(), "outside.mp4")
		writeFile(s.t, outside, "outside")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			s.t.Fatal(err)
		}
		if err := os.Symlink(outside, p); err != nil {
			s.t.Fatal(err)
		}
	}
}

// dropOriginal removes the clip's original from the first place.
func (s *stampWorld) dropOriginal() {
	s.t.Helper()
	if err := os.Remove(filepath.Join(s.fx.Dir, "c.mov")); err != nil {
		s.t.Fatal(err)
	}
}

// secondPlace is a second Repository on disk that holds the clip after the
// first: its row is the first's with another id and directory, in reach; its
// original reads "clip 2" when original is set, and its derivative is in state
// w, reading "web video 2".
func (s *stampWorld) secondPlace(reach storage.ReachState, original bool, w webFile) {
	s.t.Helper()
	dir := filepath.Join(s.t.TempDir(), "second")
	if err := os.Mkdir(dir, 0o755); err != nil {
		s.t.Fatal(err)
	}
	if err := s.fx.Gen.Lifecycle.Init(dir); err != nil {
		s.t.Fatal(err)
	}
	repo := id.Nth(2000)
	m, err := repofs.NewRepoMarker(repo, "Second", repofstest.Epoch, "", "")
	if err != nil {
		s.t.Fatal(err)
	}
	if err := s.fx.Gen.Lifecycle.WriteRepoMarkerGuarded(dir, m, id.ID{}); err != nil {
		s.t.Fatal(err)
	}
	if original {
		writeFile(s.t, filepath.Join(dir, "c.mov"), "clip 2")
	}
	s.setWeb(dir, w, "web video 2")
	s.cat.also(func(l *mediastore.Located) {
		if len(l.Places) == 0 {
			s.t.Fatal("the clip has no first place")
		}
		r := l.Places[0].Repository
		r.ID, r.Path, r.Reachability = repo, dir, reach
		l.Places = append(l.Places, mediastore.Place{Path: "c.mov", RepositoryID: repo, Found: true, Repository: r})
	})
}

func writeFile(t *testing.T, p, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

// webOutcome is what a web-media request answers: a redirect, a served body,
// or the status (and, for a refusal, the code) of its error.
type webOutcome struct {
	redirect media.Variant
	body     string
	status   int
	code     problem.Code
}

// requestWeb asks for the clip's web video in variant v and, for a pinned
// variant, serves the stream.
func (s *stampWorld) requestWeb(v media.Variant) (webOutcome, error) {
	w, err := s.reads.Web(s.d.Reader(), s.fx.Reads, dl, shareToken, s.clip.String(), WebVideo, v)
	if err == nil && v == media.Unpinned {
		return webOutcome{redirect: w.Redirect}, nil
	}
	if err == nil {
		rec := httptest.NewRecorder()
		if err = Serve(s.fx.Reads, rec, httptest.NewRequest(http.MethodGet, "/x", nil), w.Stream); err == nil {
			return webOutcome{body: rec.Body.String(), status: rec.Code}, nil
		}
	}
	o := webOutcome{status: answer(s.t, err)}
	var r problem.Refusal
	if errors.As(err, &r) {
		o.code = r.Code
	}
	return o, err
}

// The web media answer each state of the original's places and of the
// derivative as the old route did (legacy: api/assetfiles/assetfiles.go:57-95,
// api/sharing/public.go:244-261, storage/locations/resolver.go:76-111): with
// no variant, the derivative when it opens and the original when it does not
// exist or there is no content, any other failure an internal error; the
// pinned web variant serves the derivative, is not found when it does not
// exist or there is no content, and any other failure is an internal error;
// the pinned original never consults the derivative. The places are tried in
// order, and the derivative is looked for only under the handle that opened
// the original. Places that are all offline are asset/offline, none that
// opens is asset/missing, and a Repository under a barrier is repository/busy
// whatever the route mapped (legacy: httpx.Normalize). Each place tried is one
// admission, and every admitted handle is released.
func TestWebMediaAnswerEachStateOfThePlacesAndTheDerivative(t *testing.T) {
	type arm = func(s *stampWorld)
	noContent := func(s *stampWorld) { s.cat.also(func(l *mediastore.Located) { l.Content = id.ID{} }) }
	web := func(w webFile) arm { return func(s *stampWorld) { s.setWeb(s.fx.Dir, w, "web video") } }
	firstOffline := func(s *stampWorld) {
		s.cat.view = func(r storagestore.Repo) storagestore.Repo {
			r.Reachability = storage.ReachOffline
			return r
		}
	}
	noPlaces := func(s *stampWorld) { s.cat.also(func(l *mediastore.Located) { l.Places = nil }) }
	busy := func(s *stampWorld) {
		b := s.coord.Enter(s.fx.Repo.ID)
		s.t.Cleanup(b.Leave)
	}
	second := func(reach storage.ReachState, original bool, w webFile) arm {
		return func(s *stampWorld) { s.secondPlace(reach, original, w) }
	}
	redirect := func(v media.Variant) webOutcome { return webOutcome{redirect: v} }
	body := func(b string) webOutcome { return webOutcome{body: b, status: 200} }
	refused := func(status int, c problem.Code) webOutcome { return webOutcome{status: status, code: c} }
	internal := webOutcome{status: 500}
	notFoundOutcome := refused(404, problem.AboutNotFound)
	offline := refused(409, problem.AssetOffline)
	missing := refused(409, problem.AssetMissing)
	busyOutcome := refused(503, problem.RepositoryBusy)

	for _, c := range []struct {
		name    string
		arms    []arm
		variant media.Variant
		want    webOutcome
		admits  int
	}{
		// No variant.
		{"unpinned, derivative present", nil, media.Unpinned, redirect(media.Web), 1},
		{"unpinned, derivative absent", []arm{web(webAbsent)}, media.Unpinned, redirect(media.Original), 1},
		{"unpinned, no content", []arm{noContent}, media.Unpinned, redirect(media.Original), 1},
		{"unpinned, derivative fails", []arm{web(webBroken)}, media.Unpinned, internal, 1},
		// Pinned web.
		{"web, derivative present", nil, media.Web, body("web video"), 1},
		{"web, derivative absent", []arm{web(webAbsent)}, media.Web, notFoundOutcome, 1},
		{"web, no content", []arm{noContent}, media.Web, notFoundOutcome, 1},
		{"web, derivative fails", []arm{web(webBroken)}, media.Web, internal, 1},
		// Pinned original.
		{"original, derivative fails", []arm{web(webBroken)}, media.Original, body("clip"), 1},
		{"original, derivative absent", []arm{web(webAbsent)}, media.Original, body("clip"), 1},
		// Places.
		{"unpinned, all places offline", []arm{firstOffline, second(storage.ReachOffline, true, webPresent)}, media.Unpinned, offline, 2},
		{"web, all places offline", []arm{firstOffline, second(storage.ReachOffline, true, webPresent)}, media.Web, offline, 2},
		{"original, all places offline", []arm{firstOffline, second(storage.ReachOffline, true, webPresent)}, media.Original, offline, 2},
		{"web, one place offline and the other without the original", []arm{firstOffline, second(storage.ReachActive, false, webPresent)}, media.Web, offline, 2},
		{"unpinned, no present place", []arm{noPlaces}, media.Unpinned, missing, 0},
		{"web, no present place", []arm{noPlaces}, media.Web, missing, 0},
		{"original, no present place", []arm{noPlaces}, media.Original, missing, 0},
		{"web, no place holds the original", []arm{(*stampWorld).dropOriginal, second(storage.ReachActive, false, webPresent)}, media.Web, missing, 2},
		{"unpinned, first place offline", []arm{firstOffline, second(storage.ReachActive, true, webPresent)}, media.Unpinned, redirect(media.Web), 2},
		{"web, first place offline", []arm{firstOffline, second(storage.ReachActive, true, webPresent)}, media.Web, body("web video 2"), 2},
		{"original, first place offline", []arm{firstOffline, second(storage.ReachActive, true, webPresent)}, media.Original, body("clip 2"), 2},
		{"web, first place without the original", []arm{(*stampWorld).dropOriginal, second(storage.ReachActive, true, webPresent)}, media.Web, body("web video 2"), 2},
		{"unpinned, derivative only at the second place", []arm{web(webAbsent), second(storage.ReachActive, true, webPresent)}, media.Unpinned, redirect(media.Original), 1},
		{"web, derivative only at the second place", []arm{web(webAbsent), second(storage.ReachActive, true, webPresent)}, media.Web, notFoundOutcome, 1},
		// A Repository under a barrier.
		{"unpinned, busy", []arm{busy}, media.Unpinned, busyOutcome, 1},
		{"web, busy", []arm{busy}, media.Web, busyOutcome, 1},
		{"original, busy", []arm{busy}, media.Original, busyOutcome, 1},
		{"web, all places offline or busy", []arm{busy, second(storage.ReachOffline, true, webPresent)}, media.Web, busyOutcome, 2},
		{"web, first place busy", []arm{busy, second(storage.ReachActive, true, webPresent)}, media.Web, body("web video 2"), 2},
		{"unpinned, first place busy", []arm{busy, second(storage.ReachActive, true, webBroken)}, media.Unpinned, internal, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newStamped(t)
			for _, a := range c.arms {
				a(s)
			}
			got, err := s.requestWeb(c.variant)
			if got != c.want {
				t.Errorf("answered %+v, want %+v: %v", got, c.want, err)
			}
			// An internal error is the derivative's own failure, as it is.
			var pe *fs.PathError
			if c.want == internal && (!errors.As(err, &pe) || !strings.HasSuffix(pe.Path, "/web.mp4") || errors.Is(err, fs.ErrNotExist)) {
				t.Errorf("want the derivative's own failure: %v", err)
			}
			if s.admits.admits != c.admits || s.admits.released+len(s.admits.refused) != s.admits.admits {
				t.Errorf("admitted %d handles (want %d), released %d, refused %d", s.admits.admits, c.admits, s.admits.released, len(s.admits.refused))
			}
		})
	}
}

// A web-media route asked for an Asset of the other type answers 400 before
// anything is opened (legacy: api/sharing/public.go:240-242).
func TestWebMediaOfTheOtherTypeIsABadRequest(t *testing.T) {
	for _, c := range []struct {
		name  string
		asset func(s *stampWorld) id.ID
		kind  WebKind
		want  string
	}{
		{"photo as video", func(s *stampWorld) id.ID { return s.photo }, WebVideo, "asset is not video"},
		{"video as audio", func(s *stampWorld) id.ID { return s.clip }, WebAudio, "asset is not audio"},
	} {
		for _, v := range []media.Variant{media.Unpinned, media.Web, media.Original} {
			t.Run(c.name+", "+string(v), func(t *testing.T) {
				s := newStamped(t)
				_, err := s.reads.Web(s.d.Reader(), s.fx.Reads, dl, shareToken, c.asset(s).String(), c.kind, v)
				var r problem.Refusal
				if !errors.As(err, &r) || r.Code != problem.AboutBadRequest || !strings.Contains(err.Error(), c.want) {
					t.Errorf("want 400 %q: %v", c.want, err)
				}
				if s.admits.admits != 0 {
					t.Errorf("admitted %d handles, want none", s.admits.admits)
				}
			})
		}
	}
}

// A web route's pinned original obeys the link's flags as the original route
// does: without both allow_download and include_originals it is not found,
// after the kind check and before any file is opened; the web variant and the
// unpinned URL are unchanged; with both flags the original streams (DESIGN
// 9.5, amendment 566).
func TestWebMediaPinnedOriginalObeysTheShareFlags(t *testing.T) {
	links := []struct {
		name string
		link stampLink
		ok   bool
	}{
		{"without downloads", stampLink{includeOriginals: true}, false},
		{"without originals (view-only)", stampLink{}, false},
		{"with downloads but no originals", stampLink{allowDownload: true}, false},
		{"both flags", stampLink{allowDownload: true, includeOriginals: true}, true},
	}
	kinds := []struct {
		name          string
		asset         func(s *stampWorld) id.ID
		kind          WebKind
		original, web string
	}{
		{"video", func(s *stampWorld) id.ID { return s.clip }, WebVideo, "clip", "web video"},
		{"audio", func(s *stampWorld) id.ID { return s.song }, WebAudio, "song", "web audio"},
	}
	for _, l := range links {
		for _, m := range kinds {
			t.Run(l.name+", "+m.name, func(t *testing.T) {
				l.link.audio = true
				request := func(s *stampWorld, v media.Variant) (Web, *httptest.ResponseRecorder, error) {
					w, err := s.reads.Web(s.d.Reader(), s.fx.Reads, dl, shareToken, m.asset(s).String(), m.kind, v)
					if err != nil || v == media.Unpinned {
						return w, nil, err
					}
					rec, err := s.serve(w.Stream)
					return w, rec, err
				}

				s := newStampedWith(t, l.link)
				_, rec, err := request(s, media.Original)
				if l.ok {
					if err := served(rec, err, m.original); err != nil {
						t.Errorf("original: %v", err)
					}
				} else {
					var r problem.Refusal
					if !errors.As(err, &r) || r.Code != problem.AboutNotFound || answer(t, err) != 404 {
						t.Errorf("original: want 404 about/not-found, got %v", err)
					}
					if s.admits.admits != 0 {
						t.Errorf("original: admitted %d handles, want none", s.admits.admits)
					}
				}

				s = newStampedWith(t, l.link)
				if _, rec, err := request(s, media.Web); served(rec, err, m.web) != nil {
					t.Errorf("web: %v", served(rec, err, m.web))
				}
				s = newStampedWith(t, l.link)
				if w, _, err := request(s, media.Unpinned); err != nil || w.Redirect != media.Web {
					t.Errorf("unpinned: %+v %v, want the redirect to the web variant", w, err)
				}
			})
		}
	}
}

// A photo pinned to the original is refused 400 by its kind first, whatever
// the link's flags (share-public-refusals, "photo as web-video, pinned").
func TestWebMediaPhotoPinnedToTheOriginalIsABadRequestOnAViewOnlyLink(t *testing.T) {
	for _, l := range []stampLink{{}, {allowDownload: true}, {includeOriginals: true}} {
		s := newStampedWith(t, l)
		_, err := s.reads.Web(s.d.Reader(), s.fx.Reads, dl, shareToken, s.photo.String(), WebVideo, media.Original)
		var r problem.Refusal
		if !errors.As(err, &r) || r.Code != problem.AboutBadRequest || !strings.Contains(err.Error(), "asset is not video") {
			t.Errorf("%+v: want 400 %q: %v", l, "asset is not video", err)
		}
		if s.admits.admits != 0 {
			t.Errorf("%+v: admitted %d handles, want none", l, s.admits.admits)
		}
	}
}
