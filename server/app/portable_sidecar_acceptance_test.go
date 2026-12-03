package app

import (
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	assetsapi "server/internal/api/assets"
	"server/internal/storage/assetsidecar"
	"server/internal/storage/layout"
)

// repositorySidecars reads every asset sidecar in the Repository's mirror
// tree, keyed by its path below user/assets/.
func repositorySidecars(t *testing.T, repositoryPath string) map[string]assetsidecar.Record {
	t.Helper()
	local, err := layout.AssetSidecarDir().Local()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(repositoryPath, local)
	records := map[string]assetsidecar.Record{}
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		record, err := assetsidecar.Parse(data)
		if err != nil {
			return err
		}
		relative, _ := filepath.Rel(root, path)
		records[filepath.ToSlash(relative)] = record
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return records
}

// Portable asset sidecars, Phase 2 (rc.1 step SC2): a rating, a like, and a
// user tag set through the API reach the entry's sidecar in its Repository
// without any further request, bound to the Asset's content hash; clearing
// them removes the sidecar again.
func TestUserFactsReachTheRepositorySidecar(t *testing.T) {
	const filename = "sidecar-facts.jpg"
	server := startBlackboxServer(t)
	repository := server.createRepository("Sidecars", "sidecars")
	server.upload(repository, filename, blackboxJPEG(t, 90, "sidecar-facts"))
	var listed []blackboxAsset
	if !waitFor(time.Minute, func() bool { listed = server.listByFilename(filename); return len(listed) == 1 }) {
		t.Fatalf("the upload never appeared in browse: %+v", listed)
	}
	assetID := listed[0].AssetID
	server.waitProcessingSettled()
	if got := repositorySidecars(t, repository.Path); len(got) != 0 {
		t.Fatalf("an Asset without facts has sidecars: %+v", got)
	}

	server.setRatingAndLike(assetID, 4, true)
	server.addTag(assetID, "kept-by-the-user")
	var sidecars map[string]assetsidecar.Record
	reached := waitFor(30*time.Second, func() bool {
		sidecars = repositorySidecars(t, repository.Path)
		for _, record := range sidecars {
			return record.Rating != nil && *record.Rating == 4 && record.Liked && strings.Join(record.Tags, ",") == "kept-by-the-user"
		}
		return false
	})
	if !reached || len(sidecars) != 1 {
		t.Fatalf("the facts never reached one sidecar: %+v", sidecars)
	}
	for name, record := range sidecars {
		if !strings.HasSuffix(name, filename+".json") {
			t.Errorf("sidecar %q is not at its entry's mirror path", name)
		}
		if hash := server.asset(assetID).Hash; hash == nil || record.ContentHash != *hash {
			t.Errorf("sidecar is bound to %q, want the Asset's hash %v", record.ContentHash, hash)
		}
	}

	server.setRatingAndLike(assetID, 0, false)
	var response assetsapi.AssetTagsResponseDTO
	server.mustJSON(http.MethodGet, "/api/v1/assets/"+url.PathEscape(assetID)+"/tags", nil, &response)
	for _, tag := range response.Tags {
		if tag.TagName == "kept-by-the-user" {
			server.mustJSON(http.MethodDelete, "/api/v1/assets/"+url.PathEscape(assetID)+"/tags/"+strconv.Itoa(int(tag.TagID)), nil, nil)
		}
	}
	if !waitFor(30*time.Second, func() bool { sidecars = repositorySidecars(t, repository.Path); return len(sidecars) == 0 }) {
		t.Fatalf("cleared facts left sidecars behind: %+v", sidecars)
	}
}
