//go:build !unix

package repofs

import "io/fs"

// TODO(port): the identity of a file (device and inode) is unknown off unix, so
// every FileIdentity has Ino 0 and never Same: TrashFS.MoveBack refuses where it
// cannot prove the file is the one that moved (conservative; amendment 052
// accepts it). A platform identity (file index, volume serial) belongs here.
func devIno(fs.FileInfo) (uint64, uint64) { return 0, 0 }
