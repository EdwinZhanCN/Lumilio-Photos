//go:build !windows

package hostfs

// FileInUse is false: an open file keeps no one from moving it here.
func FileInUse(error) bool { return false }
