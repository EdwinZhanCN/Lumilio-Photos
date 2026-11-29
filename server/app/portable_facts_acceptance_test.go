package app

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// portableFacts are the user facts the portable-asset-sidecars plan carries
// in the Repository: rating, liked, and the tags a person added.
type portableFacts struct {
	Rating   int32
	Liked    bool
	UserTags string // sorted, comma separated
}

// portableFacts reads an Asset's facts through the API the viewer uses.
func (s *blackboxServer) portableFacts(assetID string) portableFacts {
	s.t.Helper()
	var facts portableFacts
	detail := s.asset(assetID)
	if detail.Rating != nil {
		facts.Rating = *detail.Rating
	}
	if detail.Liked != nil {
		facts.Liked = *detail.Liked
	}
	var userTags []string
	for name, source := range s.tags(assetID) {
		if source == "user" {
			userTags = append(userTags, name)
		}
	}
	slices.Sort(userTags)
	facts.UserTags = strings.Join(userTags, ",")
	return facts
}

// Portable asset sidecars, Phase 0 (rc.1 step SC0): a Repository opened into
// a fresh catalog loses every Asset's rating, liked flag, and user tags,
// because today they live only in the catalog that was left behind. This test
// records that loss, so it passes today. Phase 3 (SC3) inverts it into the
// plan's acceptance test: rename it
// TestFreshCatalogOpenRestoresRatingLikedAndUserTags and change
// `want := portableFacts{}` to `want := set`. Nothing else changes.
func TestFreshCatalogOpenLosesRatingLikedAndUserTags(t *testing.T) {
	const filename = "portable-facts.jpg"
	set := portableFacts{Rating: 4, Liked: true, UserTags: "kept-by-the-user,second-user-tag"}

	// The first install: an ordinary Repository, one upload, and the facts a
	// person sets on it.
	first := startBlackboxServer(t)
	repository := first.createRepository("Portable", "portable")
	first.upload(repository, filename, blackboxJPEG(t, 90, "portable-facts"))
	var listed []blackboxAsset
	if !waitFor(time.Minute, func() bool { listed = first.listByFilename(filename); return len(listed) == 1 }) {
		t.Fatalf("the upload never appeared in browse: %+v", listed)
	}
	original := listed[0]
	first.waitProcessingSettled()
	originalHash := first.asset(original.AssetID).Hash
	if originalHash == nil || *originalHash == "" {
		t.Fatal("the uploaded Asset has no content hash")
	}
	first.setRatingAndLike(original.AssetID, int(set.Rating), set.Liked)
	for _, tag := range strings.Split(set.UserTags, ",") {
		first.addTag(original.AssetID, tag)
	}
	if got := first.portableFacts(original.AssetID); got != set {
		t.Fatalf("facts in the first catalog = %+v, want %+v", got, set)
	}
	first.stop()

	// A fresh install with its own catalog. The same tree, moved whole so
	// its bytes and times are unchanged, is opened the way the Storage page
	// opens a found folder: the shared review of that folder, then open.
	second := startBlackboxServer(t)
	if err := os.Rename(repository.Path, filepath.Join(second.storageDir, "portable")); err != nil {
		t.Fatal(err)
	}
	var review struct {
		Token string   `json:"token"`
		Risks []string `json:"risks"`
	}
	second.mustJSON(http.MethodPost, "/api/v1/storage/assessments", map[string]any{
		"intent": "open_repository", "directory_name": "portable",
	}, &review)
	var opened blackboxRepository
	second.mustJSON(http.MethodPost, "/api/v1/storage/candidates/open", map[string]any{
		"directory_name": "portable", "assessment_token": review.Token, "acknowledged_risks": review.Risks,
	}, &opened)
	if opened.ID == "" {
		t.Fatalf("open returned no Repository: %+v", opened)
	}

	// The initial scan creates the Asset anew in the fresh catalog, and its
	// content hash proves it holds the same bytes.
	if !waitFor(2*time.Minute, func() bool { listed = second.listByFilename(filename); return len(listed) == 1 }) {
		t.Fatalf("the opened Repository's file never reached browse: %+v", listed)
	}
	second.waitProcessingSettled()
	if hash := second.asset(listed[0].AssetID).Hash; hash == nil || *hash != *originalHash {
		t.Fatalf("the reopened Asset's hash is %v, want %s", hash, *originalHash)
	}

	// Today the facts are gone. SC3: want := set.
	want := portableFacts{}
	if got := second.portableFacts(listed[0].AssetID); got != want {
		t.Fatalf("facts after opening into a fresh catalog = %+v, want %+v (set before: %+v)", got, want, set)
	}
}
