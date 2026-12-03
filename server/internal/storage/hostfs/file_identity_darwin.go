//go:build darwin

package hostfs

import (
	"fmt"
	"os"
	"syscall"
)

// FileIdentity returns the native identity kind, value, and change time of an
// opened file, or nils when the platform cannot prove one.
func FileIdentity(_ *os.File, info os.FileInfo) (*string, *string, *int64) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return nil, nil, nil
	}
	kind := "unix-dev-inode-v1"
	value := fmt.Sprintf("%d:%d", stat.Dev, stat.Ino)
	change := stat.Ctimespec.Sec*1_000_000_000 + stat.Ctimespec.Nsec
	return &kind, &value, &change
}
