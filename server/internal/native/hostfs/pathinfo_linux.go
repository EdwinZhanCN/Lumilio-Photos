//go:build linux

package hostfs

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

const capacityKind = capacityKindLinuxStatfs

func readMounts() ([]Mount, error) {
	f, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return ParseMountInfo(f)
}

func statVolume(path string) (volume, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return volume{}, err
	}
	bs := uint64(st.Bsize)
	v := volume{Total: st.Blocks * bs, Available: st.Bavail * bs}
	if mounts, err := readMounts(); err == nil {
		if m, ok := MountFor(mounts, path); ok {
			v.Filesystem = m.Filesystem
		}
	}
	// A zero id cannot prove a shared pool. Mount ids are never used: they
	// are namespace-local.
	if a, b := uint32(st.Fsid.X__val[0]), uint32(st.Fsid.X__val[1]); a != 0 || b != 0 {
		v.FilesystemID = fmt.Sprintf("%08x%08x", a, b)
	}
	return v, nil
}

func inspectPlatform(path string) platformInfo {
	r := platformInfo{EffectiveUID: fmt.Sprint(os.Geteuid()), EffectiveGID: fmt.Sprint(os.Getegid())}
	var st syscall.Stat_t
	if err := syscall.Stat(path, &st); err == nil {
		r.Device = fmt.Sprintf("%d", st.Dev)
		r.Inode = st.Ino
	}
	mounts, err := readMounts()
	if err != nil {
		return r
	}
	abs, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return r
	}
	if m, ok := MountFor(mounts, abs); ok {
		r.MountID, r.MountSource, r.MountPath = m.ID, m.Source, m.Path
		if r.Device == "" {
			r.Device = m.Device
		}
	}
	return r
}

func placeholderUnavailable(string) (bool, error) { return false, nil }

func isMountPoint(path string) (bool, error) {
	mounts, err := readMounts()
	if err != nil {
		return false, fmt.Errorf("read Linux mount information: %w", err)
	}
	abs, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return false, err
	}
	return MountPointIn(mounts, abs), nil
}

// FileIdentity returns the identity kind, value and change time (ns) of an
// opened file, or nils when none is provable.
func FileIdentity(_ *os.File, info os.FileInfo) (kind, value *string, changeNanos *int64) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return nil, nil, nil
	}
	k := "unix-dev-inode-v1"
	v := fmt.Sprintf("%d:%d", st.Dev, st.Ino)
	c := st.Ctim.Sec*1_000_000_000 + st.Ctim.Nsec
	return &k, &v, &c
}
