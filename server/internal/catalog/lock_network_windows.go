package catalog

import (
	"path/filepath"

	"lumilio.dev/server/internal/native/hostfs"
)

// networkFilesystem reports whether the directory of path is on a share.
func networkFilesystem(path string) bool {
	return hostfs.InspectPathReadOnly(filepath.Dir(path)).NetworkFilesystem
}
