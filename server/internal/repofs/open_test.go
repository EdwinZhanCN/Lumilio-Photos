package repofs_test

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/proof"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/repofstest"
)

// A handle opens as the old OpenContext did (DESIGN 11, amendment 472).
func TestHandleOpenClassification(t *testing.T) {
	// every kind of capability opens through core.run: a lifecycle call, a
	// read, a scan observation and an upload write
	calls := func(t *testing.T, f *repofstest.Fixture, repo repofs.Repo) map[string]error {
		p := mustMedia(t, "inbox/none.jpg")
		staged, err := repofs.UploadFilePath(id.Nth(8), "x.jpg")
		if err != nil {
			t.Fatal(err)
		}
		_, _, lerr := f.Gen.Lifecycle.ListReceipts(repo)
		return map[string]error{
			"Lifecycle.ListReceipts": lerr,
			"Reads.WithStream":       f.Reads.WithStream(repo, p, func(io.ReadSeeker, int64, int64) error { return nil }),
			"ScanFS.Lstat":           lstat(f, repo, p),
			"UploadFS.Stage":         f.Gen.Upload.Stage(repo, proof.MintAdmission(repo.ID, 1), staged, []byte("x")),
		}
	}
	// each asserts want of every call's error, by name
	each := func(t *testing.T, f *repofstest.Fixture, repo repofs.Repo, want func(error) bool, what string) {
		t.Helper()
		for name, err := range calls(t, f, repo) {
			if !want(err) {
				t.Errorf("%s, %s: %v", what, name, err)
			}
		}
	}
	offline := func(err error) bool {
		return errors.Is(err, repofs.ErrOffline) && !errors.Is(err, repofs.ErrMarkerIdentity)
	}
	t.Run("valid", func(t *testing.T) {
		f := repofstest.New(t, "", "")
		for name, err := range calls(t, f, f.Repo) {
			switch name {
			case "Reads.WithStream", "ScanFS.Lstat": // the file is absent, the root is not
				if !errors.Is(err, fs.ErrNotExist) || errors.Is(err, repofs.ErrOffline) {
					t.Errorf("valid, %s: %v", name, err)
				}
			default:
				if err != nil {
					t.Errorf("valid, %s: %v", name, err)
				}
			}
		}
	})
	t.Run("missing file under a present root", func(t *testing.T) {
		f := repofstest.New(t, "", "")
		p := mustMedia(t, "inbox/none.jpg")
		err := f.Reads.WithStream(f.Repo, p, func(io.ReadSeeker, int64, int64) error { return nil })
		if !errors.Is(err, fs.ErrNotExist) || errors.Is(err, repofs.ErrOffline) {
			t.Errorf("WithStream: %v", err)
		}
		if err := lstat(f, f.Repo, p); !errors.Is(err, fs.ErrNotExist) || errors.Is(err, repofs.ErrOffline) {
			t.Errorf("Lstat: %v", err)
		}
	})
	t.Run("missing root", func(t *testing.T) {
		f := repofstest.New(t, "", "")
		gone := f.Repo
		gone.Dir = filepath.Join(f.Dir, "nowhere")
		each(t, f, gone, func(err error) bool {
			return offline(err) && !errors.Is(err, fs.ErrNotExist) && strings.Contains(err.Error(), "nowhere")
		}, "missing root")
	})
	t.Run("regular file as root", func(t *testing.T) {
		f := repofstest.New(t, "", "")
		f.Write(t, "a-file", "x", 0o644)
		file := f.Repo
		file.Dir = filepath.Join(f.Dir, "a-file")
		each(t, f, file, offline, "file as root")
	})
	t.Run("missing marker", func(t *testing.T) {
		f := repofstest.New(t, "", "")
		if err := os.Remove(filepath.Join(f.Dir, ".lumiliorepo")); err != nil {
			t.Fatal(err)
		}
		each(t, f, f.Repo, offline, "missing marker")
	})
	t.Run("unreadable marker", func(t *testing.T) {
		f := repofstest.New(t, "", "")
		m := filepath.Join(f.Dir, ".lumiliorepo")
		if err := os.Remove(m); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(m, 0o755); err != nil { // EISDIR on read
			t.Fatal(err)
		}
		each(t, f, f.Repo, offline, "unreadable marker")
	})
	t.Run("another id", func(t *testing.T) {
		f := repofstest.New(t, "", "")
		other := f.Repo
		other.ID = id.Nth(5)
		each(t, f, other, func(err error) bool {
			return errors.Is(err, repofs.ErrMarkerIdentity) && !errors.Is(err, repofs.ErrOffline) && strings.Contains(err.Error(), "marker names")
		}, "another id")
	})
	t.Run("corrupt marker", func(t *testing.T) {
		f := repofstest.New(t, "", "")
		if err := os.WriteFile(filepath.Join(f.Dir, ".lumiliorepo"), []byte("::"), 0o644); err != nil {
			t.Fatal(err)
		}
		each(t, f, f.Repo, func(err error) bool {
			return errors.Is(err, repofs.ErrMarkerIdentity) && !errors.Is(err, repofs.ErrOffline) && strings.Contains(err.Error(), "marker is corrupt")
		}, "corrupt marker")
	})
	t.Run("barrier-bound reads no marker", func(t *testing.T) {
		f := repofstest.New(t, "", "")
		bound := repofs.UnderBarrier(f.Gen.Lifecycle, tokenFunc(func(id.ID) error { return nil }))
		if err := os.Remove(filepath.Join(f.Dir, ".lumiliorepo")); err != nil {
			t.Fatal(err)
		}
		if _, _, err := bound.ListReceipts(f.Repo); err != nil {
			t.Fatalf("bound, no marker: %v", err)
		}
		other := f.Repo
		other.ID = id.Nth(5)
		if _, _, err := bound.ListReceipts(other); err != nil {
			t.Fatalf("bound, other id: %v", err)
		}
		gone := f.Repo
		gone.Dir = filepath.Join(f.Dir, "nowhere")
		if _, _, err := bound.ListReceipts(gone); !errors.Is(err, repofs.ErrOffline) {
			t.Fatalf("bound, missing root: %v", err)
		}
	})
}

func lstat(f *repofstest.Fixture, repo repofs.Repo, p repofs.Path) error {
	_, err := f.Scan.Lstat(repo, p)
	return err
}

func TestUnreachable(t *testing.T) {
	cause := errors.New("no such device")
	err := repofs.Unreachable("/mnt/x", cause)
	if !errors.Is(err, repofs.ErrOffline) || errors.Is(err, cause) || !strings.Contains(err.Error(), "/mnt/x: no such device") {
		t.Errorf("other cause: %v", err)
	}
	err = repofs.Unreachable("/mnt/x", &fs.PathError{Op: "open", Path: "/mnt/x", Err: fs.ErrNotExist})
	if !errors.Is(err, repofs.ErrOffline) || errors.Is(err, fs.ErrNotExist) {
		t.Errorf("not exist keeps no os error: %v", err)
	}
	err = repofs.Unreachable("/mnt/x", &fs.PathError{Op: "open", Path: "/mnt/x", Err: fs.ErrPermission})
	if errors.Is(err, repofs.ErrOffline) || !errors.Is(err, fs.ErrPermission) {
		t.Errorf("permission: %v", err)
	}
}
