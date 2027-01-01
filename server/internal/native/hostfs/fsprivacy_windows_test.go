package hostfs

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// letEveryoneIn replaces the access list of path with one that admits
// everyone, here and in what is created below.
func letEveryoneIn(t *testing.T, path string) {
	t.Helper()
	everyone, err := windows.CreateWellKnownSid(windows.WinWorldSid)
	if err != nil {
		t.Fatal(err)
	}
	acl, err := fullControl(windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT, everyone)
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		t.Fatal(err)
	}
}

func private(t *testing.T, path string) bool {
	t.Helper()
	p, err := IsPrivate(path)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPrivateAccess(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	letEveryoneIn(t, dir)
	open := filepath.Join(dir, "open")
	if err := os.WriteFile(open, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if private(t, dir) || private(t, open) {
		t.Fatal("what everyone can reach is reported private")
	}
	// A mode with group or other bits leaves what the path inherits.
	if err := ApplyDirectoryMode(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if private(t, dir) {
		t.Fatal("0755 made the directory private")
	}
	if err := ApplyFileMode(open, 0o600); err != nil {
		t.Fatal(err)
	}
	if !private(t, open) || private(t, dir) {
		t.Fatal("0600 is for the file alone")
	}
	if err := RequirePrivateDirectory(dir); err != nil {
		t.Fatal(err)
	}
	// What is created in a private directory inherits its list.
	made := filepath.Join(dir, "made")
	if err := os.WriteFile(made, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !private(t, dir) || !private(t, made) {
		t.Fatal("the directory or what was created in it is not private")
	}
	if b, err := os.ReadFile(made); err != nil || string(b) != "x" {
		t.Fatalf("this user lost access: %q, %v", b, err)
	}
	if _, err := IsPrivate(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("missing path gave no error")
	}
	if err := ApplyFileMode(filepath.Join(dir, "missing"), 0o644); err == nil {
		t.Fatal("a mode on a missing path gave no error")
	}
	// Renamed out of it, the file keeps the list until it is given the other's.
	moved := filepath.Join(t.TempDir(), "moved")
	letEveryoneIn(t, filepath.Dir(moved))
	if err := os.Rename(made, moved); err != nil {
		t.Fatal(err)
	}
	if !private(t, moved) {
		t.Fatal("a rename changed the access of the file")
	}
	if err := InheritAccess(moved); err != nil {
		t.Fatal(err)
	}
	if private(t, moved) {
		t.Fatal("the file did not take the access of its directory")
	}
	if !isVolumeRoot(filepath.VolumeName(dir)+`\`) || isVolumeRoot(dir) {
		t.Fatal("the root of the volume is not told from a directory")
	}
}
