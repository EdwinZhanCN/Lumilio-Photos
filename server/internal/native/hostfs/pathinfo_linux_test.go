//go:build linux

package hostfs

import "testing"

func TestIsLinuxMountPoint(t *testing.T) {
	if ok, err := IsLinuxMountPoint("/proc"); err != nil || !ok {
		t.Fatalf("/proc = %v, %v", ok, err)
	}
	if ok, err := IsLinuxMountPoint(t.TempDir() + "/nested"); err != nil || ok {
		t.Fatalf("nested = %v, %v", ok, err)
	}
}
