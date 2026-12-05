package storage

import (
	"errors"
	"path/filepath"
	"strings"
)

// ErrPathNotAllowed reports that a requested repository location is not
// permitted by the active path policy.
var ErrPathNotAllowed = errors.New("repository path is not allowed")

// isInsidePhotosLibrary reports whether any component of the path is a
// .photoslibrary (or .aplibrary) bundle.
func isInsidePhotosLibrary(path string) bool {
	for _, component := range strings.Split(path, string(filepath.Separator)) {
		lowered := strings.ToLower(component)
		if strings.HasSuffix(lowered, ".photoslibrary") || strings.HasSuffix(lowered, ".aplibrary") {
			return true
		}
	}
	return false
}
