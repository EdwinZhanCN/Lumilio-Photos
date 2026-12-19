//go:build linux

package hostfs

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestInspectPathOnRealDirectory(t *testing.T) {
	dir := t.TempDir()
	info := InspectPath(dir)
	if !info.Writable || !info.CapacityKnown || info.TotalBytes == 0 || info.AvailableBytes > info.TotalBytes {
		t.Fatalf("bad facts: %+v", info)
	}
	if info.Filesystem == "" || info.CanonicalPath == "" || info.MountFingerprint == "" || info.MountPath == "" {
		t.Fatalf("identity unresolved: %+v", info)
	}
	if !info.CaseBehaviorKnown {
		t.Fatalf("case behaviour unknown: %+v", info)
	}
	sibling := t.TempDir()
	again := InspectPath(sibling)
	if info.CapacityGroupKey != again.CapacityGroupKey || info.MountFingerprint != again.MountFingerprint {
		t.Fatalf("siblings differ: %q/%q %q/%q", info.CapacityGroupKey, again.CapacityGroupKey, info.MountFingerprint, again.MountFingerprint)
	}
	ro := InspectPathReadOnly(dir)
	if ro.Writable || ro.CaseBehaviorKnown || ro.MountFingerprint != info.MountFingerprint {
		t.Fatalf("read-only inspect: %+v", ro)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Fatalf("probe files left behind: %v", left)
	}
}

func TestInspectPathFollowsSymlinks(t *testing.T) {
	root := t.TempDir()
	link := filepath.Join(root, "link")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(root)
	if got := InspectPathReadOnly(link).CanonicalPath; got != want {
		t.Fatalf("canonical = %q, want %q", got, want)
	}
}

func TestInspectPathMissing(t *testing.T) {
	info := InspectPathReadOnly(filepath.Join(t.TempDir(), "missing"))
	if info.CapacityKnown || info.CapacityGroupKey != "" {
		t.Fatalf("missing path has facts: %+v", info)
	}
}

func TestFileIdentity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	st, _ := f.Stat()
	kind, value, change := FileIdentity(f, st)
	if kind == nil || value == nil || change == nil || *kind != "unix-dev-inode-v1" || *value == "" || *change <= 0 {
		t.Fatalf("identity = %v %v %v", kind, value, change)
	}
	if k, v, c := FileIdentity(f, fakeInfo{}); k != nil || v != nil || c != nil {
		t.Fatal("identity of a non-stat FileInfo")
	}
}

type fakeInfo struct{ os.FileInfo }

func (fakeInfo) Sys() any { return nil }

func TestIsLinuxMountPoint(t *testing.T) {
	if ok, err := IsLinuxMountPoint("/proc"); err != nil || !ok {
		t.Fatalf("/proc = %v, %v", ok, err)
	}
	if ok, err := IsLinuxMountPoint(t.TempDir() + "/nested"); err != nil || ok {
		t.Fatalf("nested = %v, %v", ok, err)
	}
}

func TestInspectPathRelativeResolvesFilesystem(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	rel := InspectPathReadOnly(".")
	abs := InspectPathReadOnly(dir)
	if rel.Filesystem == "" || rel.Filesystem != abs.Filesystem || !filepath.IsAbs(rel.CanonicalPath) ||
		rel.CanonicalPath != abs.CanonicalPath || rel.MountFingerprint != abs.MountFingerprint {
		t.Fatalf("relative %+v, absolute %+v", rel, abs)
	}
}

func TestInspectLockNeverTakesTheLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.lock")
	held, err := TryLock(path, true, time.Unix(1, 0))
	if err != nil {
		t.Fatal(err)
	}
	if info, err := InspectLock(path); err != nil || info.Holder == "" {
		t.Fatalf("held lock inspected as %+v, %v", info, err)
	}
	held.Release()

	if info, err := InspectLock(path); err != nil || info != (LockInfo{}) {
		t.Fatalf("unheld lock inspected as %+v, %v", info, err)
	}
	// An inspector's descriptor stays open while a claim is taken: inspecting
	// must leave no lock state behind.
	probe, err := os.OpenFile(path, os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = probe.Close() }()
	if _, err := InspectLock(path); err != nil {
		t.Fatal(err)
	}
	again, err := TryLock(path, true, time.Unix(2, 0))
	if err != nil {
		t.Fatalf("TryLock after InspectLock: %v", err)
	}
	again.Release()
}
