package app

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"server/internal/storage/assetsidecar"
)

// waitSidecarRating waits until the sidecar of the one entry named filename
// in the Repository tree carries rating, and returns it.
func waitSidecarRating(t *testing.T, repositoryPath, filename string, rating int) assetsidecar.Record {
	t.Helper()
	var found assetsidecar.Record
	var sidecars map[string]assetsidecar.Record
	if !waitFor(30*time.Second, func() bool {
		sidecars = repositorySidecars(t, repositoryPath)
		for name, record := range sidecars {
			if strings.HasSuffix(name, "/"+filename+".json") || name == filename+".json" {
				found = record
				return record.Rating != nil && *record.Rating == rating
			}
		}
		return false
	}) {
		t.Fatalf("the sidecar of %s in %s never carried rating %d: %+v", filename, repositoryPath, rating, sidecars)
	}
	return found
}

// An independent copy of a Repository, registered beside its original, keeps
// the sidecar tree it was copied with: the register-copy moves its staging
// aside but never the asset sidecars, the copy's entries bind to the same
// Asset, and a later change of the facts reaches both trees.
func TestARegisteredCopyCarriesItsSidecarTree(t *testing.T) {
	const filename = "copied-facts.jpg"
	server := startBlackboxServer(t)
	original := server.createRepository("Original", "original")
	server.upload(original, filename, blackboxJPEG(t, 90, "copied-facts"))
	var listed []blackboxAsset
	if !waitFor(time.Minute, func() bool { listed = server.listByFilename(filename); return len(listed) == 1 }) {
		t.Fatalf("the upload never appeared in browse: %+v", listed)
	}
	assetID := listed[0].AssetID
	server.waitProcessingSettled()
	server.setRatingAndLike(assetID, 3, true)
	waitSidecarRating(t, original.Path, filename, 3)

	copyPath := filepath.Join(server.storageDir, "original-copy")
	copyTree(t, original.Path, copyPath)
	var review struct {
		Token string   `json:"token"`
		Risks []string `json:"risks"`
	}
	server.mustJSON(http.MethodPost, "/api/v1/storage/assessments", map[string]any{
		"intent": "open_repository", "directory_name": "original-copy",
	}, &review)
	var registered blackboxRepository
	server.mustJSON(http.MethodPost, "/api/v1/storage/candidates/resolve", map[string]any{
		"directory_name": "original-copy", "resolution": "add_separate",
		"assessment_token": review.Token, "acknowledged_risks": review.Risks,
	}, &registered)
	if registered.ID == "" || registered.ID == original.ID {
		t.Fatalf("register-copy returned %+v, want a new identity beside %s", registered, original.ID)
	}
	if got := repositorySidecars(t, copyPath); len(got) != 1 {
		t.Fatalf("the registered copy's sidecar tree = %+v, want the copied sidecar in place", got)
	}
	server.waitIdle(blackboxRepository{ID: registered.ID, Name: registered.Name, Path: copyPath})
	server.waitProcessingSettled()

	server.setRatingAndLike(assetID, 5, true)
	waitSidecarRating(t, original.Path, filename, 5)
	if record := waitSidecarRating(t, copyPath, filename, 5); !record.Liked {
		t.Fatalf("the copy's sidecar = %+v, want liked", record)
	}
}
