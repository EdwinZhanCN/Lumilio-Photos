//go:build unix

package repofs_test

import (
	"io/fs"
	"os"
	"syscall"
	"testing"
)

func umask() fs.FileMode {
	m := syscall.Umask(0)
	syscall.Umask(m)
	return fs.FileMode(m)
}

// mode is what a creation at perm leaves under the process umask.
func mode(perm fs.FileMode) fs.FileMode { return perm &^ umask() }

// set is what giving an entry the mode perm leaves.
func set(perm fs.FileMode) fs.FileMode { return perm }

func ident(t *testing.T, path string) (uint64, uint64) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	st := info.Sys().(*syscall.Stat_t)
	return uint64(st.Dev), uint64(st.Ino) //nolint:unconvert // int32 on other unixes
}
