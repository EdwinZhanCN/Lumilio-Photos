//go:build darwin

package hostfs

import "golang.org/x/sys/unix"

func renameNoReplaceAt(fromFd int, from string, toFd int, to string) error {
	return unix.RenameatxNp(fromFd, from, toFd, to, unix.RENAME_EXCL)
}
