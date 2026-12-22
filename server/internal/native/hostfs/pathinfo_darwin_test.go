//go:build darwin

package hostfs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The mount path names the volume the capacity was sampled from: a label for
// another volume would credit its free space to the wrong storage. Firmlinks
// keep it from always being a prefix of the path.
func TestMountPathNamesTheSampledVolume(t *testing.T) {
	info := InspectPathReadOnly(t.TempDir())
	if !filepath.IsAbs(info.MountPath) {
		t.Fatalf("mount path %q", info.MountPath)
	}
	if !strings.HasPrefix(info.CapacityGroupKey, capacityKindDarwinStatfs+":"+strings.ToLower(info.Filesystem)+":") {
		t.Fatalf("capacity group key %q of filesystem %q", info.CapacityGroupKey, info.Filesystem)
	}
	if mount := InspectPathReadOnly(info.MountPath); mount.CapacityGroupKey != info.CapacityGroupKey {
		t.Fatalf("mount path %q is %q, want %q", info.MountPath, mount.CapacityGroupKey, info.CapacityGroupKey)
	}
}

func TestLocalFileIsMaterialized(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "photo.jpg"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := RequireMaterializable(dir); err != nil {
		t.Fatal(err)
	}
}
