package statefs_test

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"lumilio.dev/server/internal/statefs"
)

func TestSecretKeyDanglingSymlinkTerminates(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "secret.key")
	if err := os.Symlink(filepath.Join(dir, "missing-target"), path); err != nil {
		t.Fatal(err)
	}
	if _, err := statefs.LoadOrCreateSecretKey(path); err == nil {
		t.Fatal("dangling symlink key path: want an error, got none")
	}
}

// The umask is process-wide. This test is deliberately serial: Go runs
// t.Parallel tests only after every serial test has finished, and the umask is
// restored before this one returns, so no other test sees it.
func TestSecretKeyCreatedMode0600UnderRestrictiveUmask(t *testing.T) {
	// TempDir first: under umask 0277 its own directory would not be writable.
	path := filepath.Join(t.TempDir(), "state", "secret.key")
	old := syscall.Umask(0o277)
	defer syscall.Umask(old)
	if _, err := statefs.LoadOrCreateSecretKey(path); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("key mode = %v, want 0600", got)
	}
}
