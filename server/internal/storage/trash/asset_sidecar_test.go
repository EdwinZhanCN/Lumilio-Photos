package trash

import (
	"strings"
	"testing"
	"time"

	hashutil "server/internal/media/hash"
	"server/internal/storage/assetsidecar"
	"server/internal/storage/layout"
)

// A trashed file keeps its asset sidecar at its original path. When the
// Trash is rebuilt into a catalog that does not know the file (a Repository
// opened into a new catalog), the adopted Asset restores the sidecar's
// rating, liked flag, and user tags, and Restore keeps them.
func TestTheRebuiltTrashRestoresTheFactsOfAnAdoptedFile(t *testing.T) {
	f := newFixture(t)
	repository := f.addRepository("photos")
	const contents = "photo a"
	f.write(repository, "trips/a.jpg", contents)
	f.index(repository)
	original := f.assetAt(repository, "trips/a.jpg")
	if _, err := f.trash.Delete(f.ctx, f.request(original)); err != nil {
		t.Fatal(err)
	}
	contentHash, err := hashutil.CalculateReaderHash(strings.NewReader(contents), hashutil.AlgorithmBLAKE3)
	if err != nil {
		t.Fatal(err)
	}
	files, err := f.files.OpenContext(f.ctx, repository)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := layout.ParseMedia("trips/a.jpg")
	if err != nil {
		t.Fatal(err)
	}
	rating := 4
	if skip, err := assetsidecar.Write(files, entry, assetsidecar.Record{
		Content: assetsidecar.Content{HashAlgorithm: assetsidecar.HashAlgorithm, ContentHash: contentHash, Size: int64(len(contents))},
		Facts:   assetsidecar.Facts{Rating: &rating, Liked: true, Tags: []string{"trip"}}, UpdatedAt: time.Now(),
	}); err != nil || skip != "" {
		t.Fatalf("write sidecar: skip %q, %v", skip, err)
	}
	files.Close()
	// The new catalog knows neither the Asset nor its trashed file.
	for _, forget := range []string{`DELETE FROM repository_entries WHERE asset_id = ?`, `DELETE FROM assets WHERE asset_id = ?`} {
		if _, err := f.database.SQL.ExecContext(f.ctx, forget, original); err != nil {
			t.Fatal(err)
		}
	}

	f.rebuild(repository, 1)

	adopted := f.assetAtAnyState(repository, "trips/a.jpg")
	if adopted == original {
		t.Fatal("the rebuild found the forgotten Asset")
	}
	check := func(when string) {
		t.Helper()
		metadata := f.userMetadata(adopted)
		if metadata.rating != 4 || !metadata.liked || len(metadata.tags) != 1 || metadata.tags[0] != "trip" {
			t.Fatalf("facts %s = rating %d liked %t tags %v, want the sidecar's 4, true, [trip]", when, metadata.rating, metadata.liked, metadata.tags)
		}
	}
	check("after the rebuild")
	if _, err := f.trash.Restore(f.ctx, f.request(adopted)); err != nil {
		t.Fatal(err)
	}
	check("after the restore")
}
