//go:build unix

package hostfs

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPrivateModes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if p, err := IsPrivate(dir); err != nil || p {
		t.Fatalf("0755 dir private = %v, %v", p, err)
	}
	if err := ApplyDirectoryMode(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "secret")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if p, _ := IsPrivate(file); p {
		t.Fatal("0644 file reported private")
	}
	if err := ApplyFileMode(file, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{dir, file} {
		if ok, err := IsPrivate(p); err != nil || !ok {
			t.Fatalf("%s private = %v, %v", p, ok, err)
		}
	}
	if _, err := IsPrivate(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("missing path gave no error")
	}
}

func TestRequirePrivateDirectoryRefusesAndChangesNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := RequirePrivateDirectory(dir); err == nil {
		t.Fatal("a directory others can reach was accepted")
	}
	if p, err := IsPrivate(dir); err != nil || p {
		t.Fatalf("a refused directory was changed: %v, %v", p, err)
	}
	if err := ApplyDirectoryMode(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := RequirePrivateDirectory(dir); err != nil {
		t.Fatal(err)
	}
}
