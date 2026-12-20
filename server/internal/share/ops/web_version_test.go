package ops

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/share"
)

// dropLarge removes the photo's large thumbnail file: its row stays.
func (s *stampWorld) dropLarge() {
	s.t.Helper()
	p, err := repofs.ArtifactPath(repofs.ArtifactID{SourceFence: s.photoContent.String(), Stage: derivativesStage, PipelineVersion: pipeline.Version, Name: pipeline.Large.FileName()})
	if err != nil {
		s.t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(s.fx.Dir, filepath.FromSlash(p.String()))); err != nil {
		s.t.Fatal(err)
	}
}

// On a link with Allow download and without Include originals, each Asset's
// web version is a download: the photo's large WebP, the video's web MP4 and
// the audio's web MP3, named after the original.
func TestWebVersionServesEachTypesWebFile(t *testing.T) {
	s := newStampedWith(t, stampLink{allowDownload: true, audio: true})
	for _, c := range []struct {
		asset             id.ID
		body, name, ctype string
	}{
		{s.photo, "large thumb", "a.webp", "image/webp"},
		{s.clip, "web video", "c.mp4", "video/mp4"},
		{s.song, "web audio", "d.mp3", "audio/mpeg"},
	} {
		st, err := s.reads.WebVersion(s.d.Reader(), dl, shareToken, c.asset.String())
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		rec, err := s.serve(st)
		if err := served(rec, err, c.body); err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		h := rec.Header()
		if h.Get("Content-Type") != c.ctype || h.Get("Content-Disposition") != `attachment; filename=`+c.name || h.Get("Cache-Control") != noStore {
			t.Errorf("%s: headers %v", c.name, h)
		}
	}
}

// A web version that has not been produced is not found: the original is
// never served in its place.
func TestWebVersionNeverFallsBackToTheOriginal(t *testing.T) {
	s := newStampedWith(t, stampLink{allowDownload: true, includeOriginals: true})
	s.setWeb(s.fx.Dir, webAbsent, "")
	if err := s.webVersionError(s.clip); code(t, err) != problem.AboutNotFound {
		t.Errorf("a missing web video: %v", err)
	}
	s.dropLarge()
	if err := s.webVersionError(s.photo); code(t, err) != problem.AboutNotFound {
		t.Errorf("a missing large thumbnail: %v", err)
	}
}

// webVersionError asks for an Asset's web version and serves it: the refusal
// of either, or an error that says what was served instead.
func (s *stampWorld) webVersionError(aid id.ID) error {
	s.t.Helper()
	st, err := s.reads.WebVersion(s.d.Reader(), dl, shareToken, aid.String())
	if err != nil {
		return err
	}
	rec, err := s.serve(st)
	if err != nil {
		return err
	}
	return fmt.Errorf("served %d %q", rec.Code, rec.Body)
}

// A link without Allow download refuses a web version before the Asset is
// looked at; one outside the share is not found.
func TestWebVersionNeedsAllowDownload(t *testing.T) {
	s := newStampedWith(t, stampLink{})
	if _, err := s.reads.WebVersion(s.d.Reader(), dl, shareToken, s.photo.String()); code(t, err) != problem.AboutForbidden || !errors.Is(err, share.ErrDownloadsDisabled) {
		t.Errorf("a view-only link: %v", err)
	}
	s = newStampedWith(t, stampLink{allowDownload: true})
	if _, err := s.reads.WebVersion(s.d.Reader(), dl, shareToken, id.Nth(999).String()); code(t, err) != problem.AboutNotFound {
		t.Errorf("an Asset outside the share: %v", err)
	}
}

// archive runs the download as the handler does: the targets, one pre-check
// per target, and the archive of the entries kept; it answers the names and
// contents of the archive's files, or the refusal.
func (s *stampWorld) archive(version string) (map[string]string, []string, error) {
	s.t.Helper()
	d, err := s.reads.ArchiveTargets(s.d.Reader(), dl, shareToken, nil, version)
	if err != nil {
		return nil, nil, err
	}
	var entries []Entry
	for _, aid := range d.Targets {
		if e, ok := s.reads.ArchiveEntry(s.d.Reader(), s.fx.Reads, dl, d, aid); ok {
			entries = append(entries, e)
		}
	}
	if err := ArchiveReady(entries); err != nil {
		return nil, nil, err
	}
	var buf bytes.Buffer
	s.reads.WriteArchive(s.fx.Reads, &buf, entries)
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		s.t.Fatal(err)
	}
	files, names := map[string]string{}, []string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			s.t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			s.t.Fatal(err)
		}
		files[f.Name], names = string(b), append(names, f.Name)
	}
	return files, names, nil
}

// Without Include originals the archive holds the web versions, in the
// snapshot's order; an Asset whose web version is missing is left out, never
// replaced by its original, and none left is 404.
func TestArchiveOfWebVersions(t *testing.T) {
	s := newStampedWith(t, stampLink{allowDownload: true, audio: true})
	files, names, err := s.archive("")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(names, []string{"a.webp", "c.mp4", "d.mp3"}) || files["a.webp"] != "large thumb" || files["c.mp4"] != "web video" || files["d.mp3"] != "web audio" {
		t.Errorf("web archive: %v %v", names, files)
	}
	s.setWeb(s.fx.Dir, webAbsent, "")
	if _, names, err := s.archive(share.VersionWeb); err != nil || !slices.Equal(names, []string{"a.webp", "d.mp3"}) {
		t.Errorf("without the web video: %v %v, want it left out and no c.mov", names, err)
	}
	s = newStampedWith(t, stampLink{allowDownload: true})
	s.setWeb(s.fx.Dir, webAbsent, "")
	s.dropLarge()
	if _, _, err := s.archive(""); code(t, err) != problem.AboutNotFound {
		t.Errorf("no web version at all: %v, want 404 and no original", err)
	}
}

// The version of an archive follows the two switches: originals only with
// Include originals, web versions with Allow download, and without a version
// the originals when the link includes them.
func TestArchiveVersionFollowsTheSwitches(t *testing.T) {
	s := newStampedWith(t, stampLink{allowDownload: true})
	if _, _, err := s.archive(share.VersionOriginal); code(t, err) != problem.AboutForbidden || !errors.Is(err, share.ErrOriginalsDisabled) {
		t.Errorf("originals from a link without them: %v", err)
	}
	s = newStampedWith(t, stampLink{allowDownload: true, includeOriginals: true})
	if files, _, err := s.archive(""); err != nil || files["a.jpg"] != "photo" || files["c.mov"] != "clip" {
		t.Errorf("the default of a link with originals: %v %v", files, err)
	}
	if files, _, err := s.archive(share.VersionWeb); err != nil || files["a.webp"] != "large thumb" || files["c.mp4"] != "web video" {
		t.Errorf("web versions from a link with originals: %v %v", files, err)
	}
	s = newStampedWith(t, stampLink{})
	if _, _, err := s.archive(share.VersionWeb); code(t, err) != problem.AboutForbidden || !errors.Is(err, share.ErrDownloadsDisabled) {
		t.Errorf("a view-only link: %v", err)
	}
	if _, _, err := s.archive("thumbnail"); code(t, err) != problem.AboutForbidden {
		t.Errorf("a view-only link refuses before the version is read: %v", err)
	}
	s = newStampedWith(t, stampLink{allowDownload: true})
	if _, _, err := s.archive("thumbnail"); code(t, err) != problem.AboutBadRequest {
		t.Errorf("an unknown version: %v", err)
	}
}
