package trash

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"server/internal/catalog/catalogtx"
	"server/internal/catalog/repo"
	"server/internal/storage"
	"server/internal/storage/assetsidecar"
	"server/internal/storage/layout"
)

// drain runs sidecar drain passes, acknowledged the way the commit
// coordinator does, until one has nothing to do.
func (f *fixture) drain() {
	f.t.Helper()
	drainer := assetsidecar.NewDrainer(f.database.ReaderQueries, f.files, nil)
	for pass := 0; pass < 10; pass++ {
		batch, err := drainer.Publish(f.ctx, assetsidecar.DefaultBatchSize)
		if err != nil {
			f.t.Fatal(err)
		}
		if batch.Empty() {
			return
		}
		if err := f.database.WithTx(f.ctx, catalogtx.OperationBackgroundCommitBatch, func(_ *sql.Tx, queries *repo.Queries) error {
			return assetsidecar.AcknowledgeTx(f.ctx, queries, batch, time.Now())
		}); err != nil {
			f.t.Fatal(err)
		}
	}
	f.t.Fatal("the sidecar drain did not settle")
}

// sidecarRating reads the rating of the sidecar at an entry path; ok is
// false when there is none.
func (f *fixture) sidecarRating(repository storage.Repository, relative string) (int, bool) {
	f.t.Helper()
	entry, err := layout.ParseMedia(relative)
	if err != nil {
		f.t.Fatal(err)
	}
	sidecar, err := layout.AssetSidecar(entry)
	if err != nil {
		f.t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(repository.Path, filepath.FromSlash(sidecar.String())))
	if os.IsNotExist(err) {
		return 0, false
	}
	if err != nil {
		f.t.Fatal(err)
	}
	record, err := assetsidecar.Parse(data)
	if err != nil || record.Rating == nil {
		f.t.Fatalf("sidecar of %s = %+v, %v", relative, record, err)
	}
	return *record.Rating, true
}

// ratedFile indexes a file, rates its Asset, and drains its sidecar.
func (f *fixture) ratedFile(repository storage.Repository, relative, contents string, rating int) uuid.UUID {
	f.t.Helper()
	f.write(repository, relative, contents)
	f.index(repository)
	assetID := f.assetAt(repository, relative)
	f.setRating(assetID, rating)
	f.drain()
	if got, ok := f.sidecarRating(repository, relative); !ok || got != rating {
		f.t.Fatalf("setup: %s sidecar rating %d (present %t), want %d", relative, got, ok, rating)
	}
	return assetID
}

// A trashed file keeps its sidecar at its original path until it is purged,
// and a restore brings the file back with its facts and its sidecar.
func TestTrashKeepsTheSidecarAndRestoreKeepsTheFacts(t *testing.T) {
	f := newFixture(t)
	repository := f.addRepository("photos")
	assetID := f.ratedFile(repository, "trips/a.jpg", "photo a", 4)

	if _, err := f.trash.Delete(f.ctx, f.request(assetID)); err != nil {
		t.Fatal(err)
	}
	f.drain()
	if got, ok := f.sidecarRating(repository, "trips/a.jpg"); !ok || got != 4 {
		t.Fatal("a trashed file lost its sidecar")
	}

	if _, err := f.trash.Restore(f.ctx, f.request(assetID)); err != nil {
		t.Fatal(err)
	}
	f.drain()
	if rating, _ := f.rating(assetID); rating != 4 {
		t.Fatalf("the restored Asset's rating = %d, want 4", rating)
	}
	if got, ok := f.sidecarRating(repository, "trips/a.jpg"); !ok || got != 4 {
		t.Fatal("the restored file has no sidecar with its rating")
	}
}

// A restore onto a path another file took meanwhile lands at a sibling
// path: the sidecar moves there, and the one left at the taken path, which
// the new file's Asset never published, is removed.
func TestARestoreToASiblingPathMovesTheSidecar(t *testing.T) {
	f := newFixture(t)
	repository := f.addRepository("photos")
	assetID := f.ratedFile(repository, "a.jpg", "original photo", 3)
	if _, err := f.trash.Delete(f.ctx, f.request(assetID)); err != nil {
		t.Fatal(err)
	}
	f.write(repository, "a.jpg", "a different photo, created later")
	f.index(repository)

	result, err := f.trash.Restore(f.ctx, f.request(assetID))
	if err != nil || len(result.Renamed) != 1 || result.Renamed[0].RestoredPath != "a (restored).jpg" {
		t.Fatalf("restore = %+v, %v; want a.jpg restored as a (restored).jpg", result, err)
	}
	f.drain()
	if got, ok := f.sidecarRating(repository, "a (restored).jpg"); !ok || got != 3 {
		t.Fatal("the sidecar did not move to the restored path")
	}
	if _, ok := f.sidecarRating(repository, "a.jpg"); ok {
		t.Fatal("the restored file's sidecar lingers at the path another file took")
	}
}

// Every purge removes the purged entry's sidecar after its transaction:
// Delete Permanently, Empty Trash, expiry, and Remove missing items. A copy
// that stays in the catalog keeps its own.
func TestEveryPurgeRemovesThePurgedEntrysSidecar(t *testing.T) {
	f := newFixture(t)
	repository := f.addRepository("photos")
	permanent := f.ratedFile(repository, "permanent.jpg", "photo permanent", 1)
	emptied := f.ratedFile(repository, "emptied.jpg", "photo emptied", 2)
	expired := f.ratedFile(repository, "expired.jpg", "photo expired", 3)
	missing := f.ratedFile(repository, "missing.jpg", "photo missing", 4)
	kept := f.ratedFile(repository, "kept.jpg", "photo kept", 5)
	if _, err := f.trash.Delete(f.ctx, f.request(permanent, emptied, expired)); err != nil {
		t.Fatal(err)
	}

	if _, err := f.trash.DeletePermanently(f.ctx, f.request(permanent)); err != nil {
		t.Fatal(err)
	}
	f.ageTrash(expired, 31*24*time.Hour)
	if _, err := f.trash.Expire(f.ctx, 30*24*time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, err := f.trash.Empty(f.ctx, f.request(), uuid.NullUUID{UUID: repository.RepoID, Valid: true}, &f.owner); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(f.path(repository, "missing.jpg")); err != nil {
		t.Fatal(err)
	}
	f.index(repository)
	if _, err := f.trash.RemoveMissing(f.ctx, RemoveMissingRequest{Request: f.request(), RepositoryID: repository.RepoID}); err != nil {
		t.Fatal(err)
	}
	f.drain()

	for _, relative := range []string{"permanent.jpg", "emptied.jpg", "expired.jpg", "missing.jpg"} {
		if _, ok := f.sidecarRating(repository, relative); ok {
			t.Errorf("the purged %s kept its sidecar", relative)
		}
	}
	for _, assetID := range []uuid.UUID{permanent, emptied, expired, missing} {
		if f.assetExists(assetID) {
			t.Fatalf("Asset %s survived its purge", assetID)
		}
	}
	if got, ok := f.sidecarRating(repository, "kept.jpg"); !ok || got != 5 || !f.assetExists(kept) {
		t.Fatal("a file outside the purges lost its sidecar")
	}
}
