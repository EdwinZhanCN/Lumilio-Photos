package storage

import (
	"path/filepath"
	"strings"
)

// PathsOverlap reports whether two canonical Location paths are one, or one
// holds the other (legacy rejectOverlappingStorageLocation,
// storage_locations.go:1243-1261): the refusal of `(none)` x `add-external`.
func PathsOverlap(a, b string) bool {
	return holds(a, b) || holds(b, a)
}

// holds reports that p is root or lies under it, by the host's separators and
// volumes.
func holds(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
