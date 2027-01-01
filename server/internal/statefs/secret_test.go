package statefs_test

import (
	"os"
	"path/filepath"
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
