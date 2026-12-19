// Package hostfs reads facts the host operating system knows about a path
// (mounts, filesystem names, capacity, file identity) and owns the OS
// advisory lock and the private-mode helpers. It decides nothing about a
// Repository: the storage unit classifies what this package reports.
package hostfs

import "strings"

// IsNetworkFilesystem reports whether a filesystem name is a network
// filesystem for PathInfo.NetworkFilesystem (legacy: hostfs/path_info.go
// isNetworkFilesystem). The list is closed and exact.
func IsNetworkFilesystem(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "nfs", "nfs4", "cifs", "smbfs", "sshfs", "9p", "ceph", "afs", "davfs", "fuse.sshfs":
		return true
	default:
		return false
	}
}

// LockUnsupportedFilesystem reports whether advisory locks are not trusted on
// a filesystem name: the old lock refused a wider set than
// IsNetworkFilesystem (legacy: hostfs/lock.go networkFilesystem). The
// condition of the old code is kept term by term.
func LockUnsupportedFilesystem(name string) bool {
	value := strings.ToLower(strings.TrimSpace(name))
	for _, prefix := range []string{"nfs", "cifs", "smb", "afp", "sshfs", "fuse.sshfs", "9p", "webdav"} {
		if value == prefix || strings.HasPrefix(value, prefix+".") || strings.HasPrefix(value, prefix+"fs") ||
			(prefix == "nfs" && strings.HasPrefix(value, "nfs")) {
			return true
		}
	}
	return false
}
