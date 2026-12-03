//go:build windows

package hostfs

import "os"

// SyncDirectory makes the directory entries of directory durable.
//
// Windows has no directory fsync equivalent. The destination file itself is
// flushed before the source link or file is removed.
func SyncDirectory(*os.File) error {
	return nil
}
