package app

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"server/internal/storage/assetsidecar"
)

// portableFacts are the user facts the portable asset sidecars carry in the
// Repository: rating, liked, and the tags a person added.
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

// Portable asset sidecars, the plan's acceptance test: a Repository opened
// into a fresh catalog keeps every Asset's rating, liked flag, and user tags.
// The first catalog's drain wrote them into the Repository's sidecar, and the
// fresh catalog's scan restores them when it creates the Asset for the entry
// again, on proven content. Phase 0 (SC0) recorded the loss this test now
// rules out; Phase 3 (SC3) inverted it with no other change.
func TestFreshCatalogOpenRestoresRatingLikedAndUserTags(t *testing.T) {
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
	// The drain publishes asynchronously from the catalog's outbox; stopping
	// before it wrote the last change would discard that change with the
	// first catalog, so the move waits for the sidecar to hold every fact.
	var sidecars map[string]assetsidecar.Record
	if !waitFor(30*time.Second, func() bool {
		sidecars = repositorySidecars(t, repository.Path)
		for _, record := range sidecars {
			return record.Rating != nil && *record.Rating == int(set.Rating) && record.Liked == set.Liked &&
				strings.Join(record.Tags, ",") == set.UserTags
		}
		return false
	}) || len(sidecars) != 1 {
		t.Fatalf("the first catalog's drain never wrote the facts to one sidecar: %+v", sidecars)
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

	// The facts came back with the Asset.
	want := set
	if got := second.portableFacts(listed[0].AssetID); got != want {
		t.Fatalf("facts after opening into a fresh catalog = %+v, want %+v (set before: %+v)", got, want, set)
	}
}
