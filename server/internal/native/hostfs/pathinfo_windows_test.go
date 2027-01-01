package hostfs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVolumeOfATemporaryDirectory(t *testing.T) {
	info := InspectPathReadOnly(t.TempDir())
	if info.Filesystem != "ntfs" && info.Filesystem != "refs" {
		t.Errorf("filesystem %q", info.Filesystem)
	}
	if !strings.HasPrefix(info.MountSource, `\\?\Volume{`) || !strings.HasSuffix(info.MountPath, `\`) {
		t.Errorf("mounted from %q at %q", info.MountSource, info.MountPath)
	}
	if info.CapacityGroupKey == "" || !strings.HasPrefix(info.EffectiveUID, "S-1-") {
		t.Errorf("capacity group %q, user %q", info.CapacityGroupKey, info.EffectiveUID)
	}
}

// Two names of one file have one number; another file has another.
func TestFileNumberNamesTheFile(t *testing.T) {
	dir := t.TempDir()
	number := func(name string) [2]uint64 {
		t.Helper()
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		volume, index := FileNumber(f)
		return [2]uint64{volume, index}
	}
	for _, name := range []string{"a", "b"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Link(filepath.Join(dir, "a"), filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	a := number("a")
	if a[0] == 0 || a[1] == 0 || a != number("link") || a == number("b") {
		t.Fatalf("a %v, its link %v, b %v", a, number("link"), number("b"))
	}
}

// A held lock file does not keep its folder on disk.
func TestAHeldLockFileCanBeRemoved(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "repository")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	held, err := TryLock(filepath.Join(dir, ".lumiliorepo.lock"), true, time.Unix(1, 0))
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("the folder is still there: %v", err)
	}
}
