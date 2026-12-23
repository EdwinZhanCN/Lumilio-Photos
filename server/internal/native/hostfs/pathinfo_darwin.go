//go:build darwin

package hostfs

import (
	"fmt"
	"os"
	"syscall"
)

const capacityKind = capacityKindDarwinStatfs

// sfDataless (SF_DATALESS in sys/stat.h) marks a file whose contents a sync
// provider keeps elsewhere: reading it downloads it.
const sfDataless = 0x40000000

func statVolume(path string) (volume, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return volume{}, err
	}
	bs := uint64(st.Bsize)
	v := volume{Total: st.Blocks * bs, Available: st.Bavail * bs, Filesystem: cString(st.Fstypename[:])}
	// A zero id cannot prove a shared pool. Mount point names are never used:
	// firmlinks and several mount points reach one volume.
	if a, b := uint32(st.Fsid.Val[0]), uint32(st.Fsid.Val[1]); a != 0 || b != 0 {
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
	// The mount point is how macOS names storage to people: "/" or
	// "/System/Volumes/Data" for the internal disk, "/Volumes/<name>" for others.
	var fs syscall.Statfs_t
	if err := syscall.Statfs(path, &fs); err == nil {
		r.MountPath = cString(fs.Mntonname[:])
	}
	return r
}

func placeholderUnavailable(path string) (bool, error) {
	var st syscall.Stat_t
	if err := syscall.Lstat(path, &st); err != nil {
		return false, err
	}
	return st.Flags&sfDataless != 0, nil
}

func isMountPoint(string) (bool, error) { return false, nil }

// FileIdentity returns the identity kind, value and change time (ns) of an
// opened file, or nils when none is provable.
func FileIdentity(_ *os.File, info os.FileInfo) (kind, value *string, changeNanos *int64) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return nil, nil, nil
	}
	k := "unix-dev-inode-v1"
	v := fmt.Sprintf("%d:%d", st.Dev, st.Ino)
	c := st.Ctimespec.Sec*1_000_000_000 + st.Ctimespec.Nsec
	return &k, &v, &c
}

// cString is the text of a NUL-terminated field.
func cString(field []int8) string {
	text := make([]byte, 0, len(field))
	for _, c := range field {
		if c == 0 {
			break
		}
		text = append(text, byte(c))
	}
	return string(text)
}
