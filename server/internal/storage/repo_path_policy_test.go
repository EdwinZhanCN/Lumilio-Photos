package storage

import (
	"path/filepath"
	"testing"
)

func TestDetectsPhotosLibraryBundle(t *testing.T) {
	base := canonicalTempDir(t)
	for _, path := range []string{
		filepath.Join(base, "Pictures.photoslibrary"),
		filepath.Join(base, "Pictures.photoslibrary", "Masters"),
		filepath.Join(base, "Old.aplibrary", "inner"),
	} {
		if !isInsidePhotosLibrary(path) {
			t.Fatalf("path %q was not detected as a Photos library bundle", path)
		}
	}
}
