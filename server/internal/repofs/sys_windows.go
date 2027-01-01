package repofs

import (
	"io/fs"

	"lumilio.dev/server/internal/native/hostfs"
)

// renameFirst: see moveNoReplace.
const renameFirst = true

// devIno is the volume serial number and file index of the file at name. A
// Windows FileInfo does not carry them, so the file is opened; one that cannot
// be opened has no identity and is never Same (amendment 052).
func (t *tree) devIno(name string, _ fs.FileInfo) (dev, ino uint64) {
	f, err := t.root.Open(name)
	if err != nil {
		return 0, 0
	}
	defer func() { _ = f.Close() }()
	return hostfs.FileNumber(f)
}
