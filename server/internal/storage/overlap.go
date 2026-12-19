package storage

import (
	"path"
	"strings"
)

// PathsOverlap reports whether two canonical Location paths are one, or one
// holds the other (legacy rejectOverlappingStorageLocation,
// storage_locations.go:1243-1261): the refusal of `(none)` x `add-external`.
func PathsOverlap(a, b string) bool {
	a, b = path.Clean(a), path.Clean(b)
	return a == b || strictlyInside(a, b) || strictlyInside(b, a)
}

// strictlyInside is legacy pathIsStrictlyInside on slash paths: p lies under
// root and is not root itself.
func strictlyInside(root, p string) bool {
	if root == p {
		return false
	}
	if root == "/" {
		return strings.HasPrefix(p, "/")
	}
	return strings.HasPrefix(p, root+"/")
}
