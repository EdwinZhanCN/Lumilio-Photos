package hostfs

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func entries(t *testing.T, dir string) int {
	t.Helper()
	e, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	return len(e)
}

func TestScratchPath(t *testing.T) {
	root := t.TempDir()
	err := Scratch{Dir: root}.With(".mp4", func(f File) error {
		p := f.Path()
		if !filepath.IsAbs(p) || filepath.Base(p) != "out.mp4" {
			t.Errorf("path %q", p)
		}
		if _, err := os.Lstat(p); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("exists at start: %v", err)
		}
		fi, err := os.Stat(filepath.Dir(p))
		if err != nil {
			return err
		}
		if private, err := IsPrivate(filepath.Dir(p)); err != nil || !private || !fi.IsDir() {
			t.Errorf("private %v, %v", private, err)
		}
		if !strings.HasPrefix(filepath.Base(filepath.Dir(p)), "lumilio-scratch-") {
			t.Errorf("dir %q", filepath.Dir(p))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestScratchOverlappingDistinct(t *testing.T) {
	// Two uses live at once (nested) get directories of their own.
	root := t.TempDir()
	s := Scratch{Dir: root}
	err := s.With(".jpg", func(a File) error {
		return s.With(".jpg", func(b File) error {
			if filepath.Dir(a.Path()) == filepath.Dir(b.Path()) {
				t.Errorf("same directory %q", a.Path())
			}
			if n := entries(t, root); n != 2 {
				t.Errorf("%d directories, want 2", n)
			}
			return nil
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := entries(t, root); n != 0 {
		t.Errorf("%d left", n)
	}
}

func TestScratchRemoval(t *testing.T) {
	boom := errors.New("boom")
	run := func(name string, fn func(File) error, want error) {
		root := t.TempDir()
		var dir string
		got := Scratch{Dir: root}.With(".bin", func(f File) error {
			dir = filepath.Dir(f.Path())
			if err := os.WriteFile(f.Path(), []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			return fn(f)
		})
		if want == nil && got != nil || want != nil && !errors.Is(got, want) {
			t.Errorf("%s: got %v want %v", name, got, want)
		}
		if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: directory remains: %v", name, err)
		}
		if n := entries(t, root); n != 0 {
			t.Errorf("%s: %d left", name, n)
		}
	}
	run("nil", func(File) error { return nil }, nil)
	run("error", func(File) error { return boom }, boom)

	root := t.TempDir()
	func() {
		defer func() {
			if recover() == nil {
				t.Error("panic swallowed")
			}
		}()
		_ = Scratch{Dir: root}.With(".bin", func(File) error {
			s := make([]int, 0, 1)
			i := len(os.Args) + 1 // always past the end
			return errors.New(string(rune(s[i])))
		})
	}()
	if n := entries(t, root); n != 0 {
		t.Errorf("panic: %d left", n)
	}
}

func TestScratchReadAll(t *testing.T) {
	root := t.TempDir()
	data := []byte("0123456789")
	err := Scratch{Dir: root}.With(".dat", func(f File) error {
		if _, err := f.ReadAll(0); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("absent: %v", err)
		}
		if err := os.WriteFile(f.Path(), data, 0o600); err != nil {
			return err
		}
		for _, lim := range []int64{0, -1, 10, 11} {
			b, err := f.ReadAll(lim)
			if err != nil || !bytes.Equal(b, data) {
				t.Errorf("limit %d: %q %v", lim, b, err)
			}
		}
		if _, err := f.ReadAll(9); !errors.Is(err, ErrScratchTooLarge) {
			t.Errorf("limit 9: %v", err)
		}
		if _, err := f.ReadAll(1); !errors.Is(err, ErrScratchTooLarge) {
			t.Errorf("limit 1: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestScratchBadExt(t *testing.T) {
	for _, ext := range []string{"mp4", ".MP4", "./x", "", ".", ".mp4x/", ".abcdefghi", ".a.b", ".é"} {
		root := t.TempDir()
		called := false
		err := Scratch{Dir: root}.With(ext, func(File) error { called = true; return nil })
		if !errors.Is(err, fs.ErrInvalid) || called {
			t.Errorf("%q: err %v called %v", ext, err, called)
		}
		if n := entries(t, root); n != 0 {
			t.Errorf("%q: created %d", ext, n)
		}
	}
	for _, ext := range []string{".a", ".mp4", ".abcdefgh", ".a1b2"} {
		if err := (Scratch{Dir: t.TempDir()}).With(ext, func(File) error { return nil }); err != nil {
			t.Errorf("%q refused: %v", ext, err)
		}
	}
}

func TestScratchZeroUsesTempDir(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TMPDIR", root)
	t.Setenv("TMP", root) // the name on Windows
	err := Scratch{}.With(".x", func(f File) error {
		if filepath.Dir(filepath.Dir(f.Path())) != root {
			t.Errorf("under %q", f.Path())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
