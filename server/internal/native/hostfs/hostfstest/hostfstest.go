// Package hostfstest checks the facts of package hostfs in tests of the units
// that use it.
package hostfstest

import (
	"os"
	"testing"

	"lumilio.dev/server/internal/native/hostfs"
)

// CheckMode fails the test unless path has the permission bits want. Windows
// has none: there a want without group and other bits is a path only this user
// (with the system and its administrators) can reach, and any other want holds
// of every path.
func CheckMode(t testing.TB, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Error(err)
		return
	}
	if hasModeBits {
		if got := info.Mode().Perm(); got != want {
			t.Errorf("%s: mode %v, want %v", path, got, want)
		}
		return
	}
	if want&0o077 != 0 {
		return
	}
	if private, err := hostfs.IsPrivate(path); err != nil || !private {
		t.Errorf("%s: private = %v, %v", path, private, err)
	}
}

// PrivateDir is a temporary directory only this user can reach, and on Windows
// so is what is created in it.
func PrivateDir(t testing.TB) string {
	t.Helper()
	dir := t.TempDir()
	if err := hostfs.ApplyDirectoryMode(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}
