//go:build unix

package repofs

import (
	"io/fs"
	"syscall"
)

const renameFirst = false

func (*tree) devIno(_ string, info fs.FileInfo) (dev, ino uint64) {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Dev), uint64(st.Ino) //nolint:unconvert // Stat_t fields are int32 or uint32 on other unixes
	}
	return 0, 0
}
