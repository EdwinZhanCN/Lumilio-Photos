//go:build darwin

package repofs

import (
	"fmt"
	"io/fs"
	"syscall"
)

// recorded is the change time (ns) and file identity ("<dev>:<ino>", decimal)
// of one FileInfo, as an entry records them (amendment 471; legacy:
// hostfs/file_identity_darwin.go). Nil, nil when info has no Stat_t.
func recorded(info fs.FileInfo) (*int64, *string) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return nil, nil
	}
	ns := int64(st.Ctimespec.Sec)*1e9 + int64(st.Ctimespec.Nsec) //nolint:unconvert // field widths differ by architecture
	id := fmt.Sprintf("%d:%d", st.Dev, st.Ino)
	return &ns, &id
}
