package hostfs

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
)

func TestRenameNoReplace(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	da, err := os.Open(a)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = da.Close() }()
	db, err := os.Open(b)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	write := func(p, s string) {
		t.Helper()
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(a, "src"), "source")
	write(filepath.Join(b, "taken"), "original")

	err = RenameNoReplace(da, "src", db, "dst")
	if errors.Is(err, errors.ErrUnsupported) {
		if runtime.GOOS == "linux" || runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
			t.Fatalf("test filesystem has no no-replace rename: %v", err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(b, "dst")); string(got) != "source" {
		t.Fatalf("moved content %q", got)
	}
	if _, err := os.Lstat(filepath.Join(a, "src")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("source remains: %v", err)
	}

	write(filepath.Join(a, "src2"), "second")
	err = RenameNoReplace(da, "src2", db, "taken")
	if !errors.Is(err, fs.ErrExist) {
		t.Fatalf("want ErrExist, got %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(b, "taken")); string(got) != "original" {
		t.Fatalf("destination changed: %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(a, "src2")); string(got) != "second" {
		t.Fatalf("source lost: %q", got)
	}
}

func TestRenameNoReplaceInvalidNames(t *testing.T) {
	d, err := os.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	for _, bad := range []string{"", ".", "..", "a/b", "/x", "a\x00b"} {
		if err := RenameNoReplace(d, bad, d, "ok"); !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("from %q: %v", bad, err)
		}
		if err := RenameNoReplace(d, "ok", d, bad); !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("to %q: %v", bad, err)
		}
	}
	if err := RenameNoReplace(nil, "a", d, "b"); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("nil dir: %v", err)
	}
}

func TestClassifyRename(t *testing.T) {
	cases := []struct {
		err  error
		want error
	}{
		{errExist, fs.ErrExist},
		{errInval, errors.ErrUnsupported},
		{errNosys, errors.ErrUnsupported},
		{errNotsup, errors.ErrUnsupported},
		{errOpnotsupp, errors.ErrUnsupported},
	}
	for _, c := range cases {
		if got := classifyRename(c.err); !errors.Is(got, c.want) {
			t.Errorf("%v: %v", c.err, got)
		}
	}
	if got := classifyRename(errAcces); errors.Is(got, fs.ErrExist) || errors.Is(got, errors.ErrUnsupported) {
		t.Errorf("EACCES misclassified: %v", got)
	}
}

var (
	errExist     error = syscall.EEXIST
	errInval     error = syscall.EINVAL
	errNosys     error = syscall.ENOSYS
	errNotsup    error = syscall.ENOTSUP
	errOpnotsupp error = syscall.EOPNOTSUPP
	errAcces     error = syscall.EACCES
)
