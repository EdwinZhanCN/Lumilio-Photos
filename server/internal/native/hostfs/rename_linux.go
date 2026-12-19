//go:build linux

package hostfs

import "golang.org/x/sys/unix"

func renameNoReplaceAt(fromFd int, from string, toFd int, to string) error {
	return unix.Renameat2(fromFd, from, toFd, to, unix.RENAME_NOREPLACE)
}
