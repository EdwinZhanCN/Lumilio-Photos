//go:build !unix && !windows

package repofs

import "io/fs"

const renameFirst = false

// devIno: the identity of a file is unknown here, so no FileIdentity is ever
// Same: TrashFS.MoveBack refuses where it cannot prove the file is the one that
// moved (amendment 052).
func (*tree) devIno(string, fs.FileInfo) (dev, ino uint64) { return 0, 0 }
