package scan

import (
	"os"
	"testing"
	"time"

	"server/internal/catalog/repo"
	"server/internal/storage"
	"server/internal/storage/assetsidecar"
)

// hasSidecar reports whether an entry path has a sidecar on disk.
func (f *fixture) hasSidecar(repository storage.Repository, relative string) bool {
	f.t.Helper()
	_, err := os.Stat(f.sidecarPath(repository, relative))
	if err != nil && !os.IsNotExist(err) {
		f.t.Fatal(err)
	}
	return err == nil
}

// rated indexes a new file, gives its Asset a rating in the catalog, and
// drains, so the file has a published sidecar.
func (f *fixture) rated(repository storage.Repository, relative, contents string, rating int) {
	f.t.Helper()
	f.write(repository, relative, contents)
	f.indexAndHash(repository)
	assetID := f.assetAt(repository, relative)
	if err := f.database.Queries.UpdateAssetRatingAndLike(f.ctx, repo.UpdateAssetRatingAndLikeParams{Rating: ratingOf(rating), AssetID: assetID}); err != nil {
		f.t.Fatal(err)
	}
	f.drain()
	if !f.hasSidecar(repository, relative) {
		f.t.Fatalf("setup: %s has no sidecar", relative)
	}
}

func (f *fixture) sidecarRating(repository storage.Repository, relative string) int {
	f.t.Helper()
	record := f.sidecar(repository, relative)
	if record.Rating == nil {
		return 0
	}
	return *record.Rating
}

// A file moved inside its Repository keeps its Asset, and the sidecar moves
// with it: the next drain writes it at the new path and removes it from the
// old one.
func TestAMovedFileTakesItsSidecarAlong(t *testing.T) {
	f := newFixture(t, 0)
	f.rated(f.primary, "inbox/a.jpg", "photo a", 4)
	assetID := f.assetAt(f.primary, "inbox/a.jpg")

	f.rename(f.primary, "inbox/a.jpg", f.primary, "trips/2026/a.jpg")
	f.indexAndHash(f.primary)
	if got := f.assetAt(f.primary, "trips/2026/a.jpg"); got != assetID {
		t.Fatalf("the moved file is bound to %s, want its Asset %s", got, assetID)
	}
	f.drain()

	if !f.hasSidecar(f.primary, "trips/2026/a.jpg") || f.sidecarRating(f.primary, "trips/2026/a.jpg") != 4 {
		t.Fatal("the moved file has no sidecar with its rating at the new path")
	}
	if f.hasSidecar(f.primary, "inbox/a.jpg") {
		t.Fatal("the moved file left its sidecar at the old path")
	}
}

// A new copy of a file whose Asset has facts gets the sidecar too, without
// any change to the facts.
func TestANewDuplicatePathGetsTheAssetsSidecar(t *testing.T) {
	f := newFixture(t, 0)
	f.rated(f.primary, "a.jpg", "photo a", 3)

	f.write(f.primary, "copies/a.jpg", "photo a")
	f.indexAndHash(f.primary)
	f.drain()

	if !f.hasSidecar(f.primary, "copies/a.jpg") || f.sidecarRating(f.primary, "copies/a.jpg") != 3 {
		t.Fatal("the duplicate path has no sidecar with the Asset's rating")
	}
}

// A missing file may come back, so its entry keeps the sidecar, kept up to
// date with facts changed while it was away; when it returns, the drain
// rewrites the sidecar at its path.
func TestAMissingFileKeepsItsSidecarAndGetsItBackWhenItReturns(t *testing.T) {
	f := newFixture(t, 0)
	f.rated(f.primary, "a.jpg", "photo a", 2)
	assetID := f.assetAt(f.primary, "a.jpg")

	f.remove(f.primary, "a.jpg")
	f.scan(f.primary)
	f.mustEntry(f.primary, "a.jpg", StateMissing)
	if err := f.database.Queries.UpdateAssetRatingAndLike(f.ctx, repo.UpdateAssetRatingAndLikeParams{Rating: ratingOf(5), AssetID: assetID}); err != nil {
		t.Fatal(err)
	}
	f.drain()
	if !f.hasSidecar(f.primary, "a.jpg") || f.sidecarRating(f.primary, "a.jpg") != 5 {
		t.Fatal("a missing file's sidecar was removed or not kept up to date")
	}

	// The sidecar is lost while the file is away; the file's return brings
	// it back.
	if err := os.Remove(f.sidecarPath(f.primary, "a.jpg")); err != nil {
		t.Fatal(err)
	}
	f.write(f.primary, "a.jpg", "photo a")
	f.indexAndHash(f.primary)
	if got := f.assetAt(f.primary, "a.jpg"); got != assetID {
		t.Fatalf("the returned file is bound to %s, want %s", got, assetID)
	}
	f.drain()
	if !f.hasSidecar(f.primary, "a.jpg") || f.sidecarRating(f.primary, "a.jpg") != 5 {
		t.Fatal("the returned file did not get its sidecar back")
	}
}

// New bytes in place re-point the Asset to the new content: the sidecar of
// the old content does not linger, the drain rewrites it for the new one.
func TestNewContentInPlaceRewritesTheSidecarForIt(t *testing.T) {
	f := newFixture(t, 0)
	f.rated(f.primary, "a.jpg", "photo a", 4)
	assetID := f.assetAt(f.primary, "a.jpg")

	f.write(f.primary, "a.jpg", "photo a, edited")
	f.indexAndHash(f.primary)
	if got := f.assetAt(f.primary, "a.jpg"); got != assetID {
		t.Fatalf("the edited file is bound to %s, want its Asset re-pointed (%s)", got, assetID)
	}
	f.drain()

	if record := f.sidecar(f.primary, "a.jpg"); record.Content != f.content(f.primary, "a.jpg") || record.Rating == nil || *record.Rating != 4 {
		t.Fatalf("the sidecar after the edit = %+v, want the new content %+v with rating 4", record, f.content(f.primary, "a.jpg"))
	}
}

// A file replaced by the bytes of an Asset this catalog never queued binds
// to that Asset, which has no facts: the old Asset's sidecar at the path is
// removed rather than left for a fresh catalog to read.
func TestAFileReboundToAnAssetWithoutFactsLosesTheOldSidecar(t *testing.T) {
	f := newFixture(t, 0)
	f.write(f.primary, "other.jpg", "other bytes")
	f.rated(f.primary, "a.jpg", "photo a", 4)
	other := f.assetAt(f.primary, "other.jpg")

	f.write(f.primary, "a.jpg", "other bytes")
	f.indexAndHash(f.primary)
	if got := f.assetAt(f.primary, "a.jpg"); got != other {
		t.Fatalf("the replaced file is bound to %s, want the existing Asset %s", got, other)
	}
	f.drain()

	if f.hasSidecar(f.primary, "a.jpg") {
		t.Fatalf("the replaced file kept the old Asset's sidecar %+v", f.sidecar(f.primary, "a.jpg"))
	}
	if f.hasSidecar(f.primary, "other.jpg") {
		t.Fatal("an Asset without facts got a sidecar")
	}
}

// A move does not end a restore's duplicate window: a duplicate found after
// the restored file moved still wins with a newer sidecar.
func TestAMoveKeepsTheDuplicateRestoreWindowOpen(t *testing.T) {
	f := newFixture(t, 0)
	older := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	newer := older.Add(24 * time.Hour)
	f.write(f.primary, "first.jpg", "same bytes")
	f.writeSidecar(f.primary, "first.jpg", f.content(f.primary, "first.jpg"), assetsidecar.Facts{Rating: stars(1)}, older)
	f.indexAndHash(f.primary)
	assetID := f.assetAt(f.primary, "first.jpg")

	f.rename(f.primary, "first.jpg", f.primary, "moved/first.jpg")
	f.indexAndHash(f.primary)
	f.drain()
	f.write(f.primary, "later.jpg", "same bytes")
	f.writeSidecar(f.primary, "later.jpg", f.content(f.primary, "later.jpg"), assetsidecar.Facts{Rating: stars(5), Liked: true}, newer)
	f.indexAndHash(f.primary)

	if got := f.facts(assetID); !sameFacts(got, facts{Rating: ratingOf(5), Liked: true}) {
		t.Fatalf("facts after the move and the duplicate = %s, want the newer sidecar's", got)
	}
}
