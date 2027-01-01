package hostfs

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// Scratch makes scratch files under Dir; the zero Scratch uses os.TempDir()
// (TMPDIR), as the old server did.
type Scratch struct{ Dir string }

// File is one scratch file: a name in a directory of its own, which the tool
// creates.
type File struct{ path string }

// Path is absolute; nothing exists at it until the tool writes it.
func (f File) Path() string { return f.path }

// ErrScratchTooLarge answers ReadAll of a file longer than the limit.
var ErrScratchTooLarge = errors.New("hostfs: scratch file is larger than the limit")

// ReadAll reads the whole file: fs.ErrNotExist when the tool wrote none,
// ErrScratchTooLarge when it is longer than limit (limit <= 0: no bound).
func (f File) ReadAll(limit int64) ([]byte, error) {
	fh, err := os.Open(f.path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = fh.Close() }()
	var r io.Reader = fh
	if limit > 0 {
		r = io.LimitReader(fh, limit+1)
	}
	b, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	if limit > 0 && int64(len(b)) > limit {
		return nil, ErrScratchTooLarge
	}
	return b, nil
}

func validScratchExt(ext string) bool {
	if len(ext) < 2 || len(ext) > 9 || ext[0] != '.' {
		return false
	}
	for i := 1; i < len(ext); i++ {
		c := ext[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}

// With makes a directory with os.MkdirTemp(dir, "lumilio-scratch-") (0700),
// names the file "out"+ext in it, runs fn, and removes the directory with all
// it holds (os.RemoveAll, deferred, so a panic removes it too) when fn
// returns, whatever fn returned; a failed removal is joined to fn's error. ext
// is "." and 1 to 8 lower-case ASCII letters or digits; any other is
// fs.ErrInvalid before anything is made.
func (s Scratch) With(ext string, fn func(f File) error) (err error) {
	if !validScratchExt(ext) {
		return &fs.PathError{Op: "scratch", Path: ext, Err: fs.ErrInvalid}
	}
	dir, err := os.MkdirTemp(s.Dir, "lumilio-scratch-")
	if err != nil {
		return err
	}
	if abs, aerr := filepath.Abs(dir); aerr == nil {
		dir = abs
	}
	defer func() {
		if rerr := os.RemoveAll(dir); rerr != nil {
			err = errors.Join(err, rerr)
		}
	}()
	if err := makePrivateWhereInherited(dir); err != nil {
		return err
	}
	return fn(File{path: filepath.Join(dir, "out"+ext)})
}
