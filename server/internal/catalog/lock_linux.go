package catalog

import (
	"path/filepath"
	"syscall"
)

// Filesystem magic numbers whose advisory locks are not reliable between
// hosts (statfs f_type): NFS, SMB, CIFS, SMB2 and 9p, and FUSE, which carries
// sshfs, davfs (webdav) and afp mounts. The old server named those by type
// (legacy: server/internal/storage/hostfs/lock.go:130-138); a FUSE mount does
// not say which it is, so every one is treated as unreliable, the
// conservative reading (queue-database E5).
var networkFilesystemTypes = map[uint32]bool{
	0x6969:     true, // NFS
	0x517B:     true, // SMB
	0xFF534D42: true, // CIFS
	0xFE534D42: true, // SMB2
	0x01021997: true, // 9p
	0x65735546: true, // FUSE: sshfs, davfs, afp
}

// networkFilesystemType classifies a statfs f_type, whose width differs
// between architectures.
func networkFilesystemType[T ~int32 | ~int64 | ~uint32 | ~uint64](fsType T) bool {
	return networkFilesystemTypes[uint32(fsType)]
}

// networkFilesystem reports whether the directory of path is on a network
// filesystem, where the old server refused to trust a lock (legacy:
// server/internal/storage/hostfs/lock.go:48).
func networkFilesystem(path string) bool {
	var st syscall.Statfs_t
	if err := syscall.Statfs(filepath.Dir(path), &st); err != nil {
		return false
	}
	return networkFilesystemType(st.Type)
}
