package assetsidecar_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"server/internal/catalog/catalogtx"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/storage"
	"server/internal/storage/access"
	"server/internal/storage/assetsidecar"
	"server/internal/storage/layout"
	"server/internal/storage/pathsemantics"
	"server/internal/storage/repocfg"
	"server/internal/storage/storagestate"
	"server/internal/storage/testfixture"
)

// drainFixture is a catalog with one owner and two active Repositories on
// disk, a drain over them, and the access coordinator its handles count in.
type drainFixture struct {
	t        *testing.T
	catalog  testfixture.CatalogRepository
	access   *access.RepositoryAccessCoordinator
	drainer  *assetsidecar.Drainer
	first    storage.Repository
	second   storage.Repository
	contents int
}

func newDrainFixture(t *testing.T) *drainFixture {
	t.Helper()
	catalog := testfixture.NewCatalogRepository(t, "drain")
	f := &drainFixture{t: t, catalog: catalog, access: access.NewRepositoryAccessCoordinator(), first: catalog.Repository}
	if err := layout.Init(f.first.Path); err != nil {
		t.Fatal(err)
	}
	f.second = f.addRepository("copy")
	// The factory re-reads nothing from the catalog: the drain passes the
	// row it read, so a test controls reachability through that row.
	f.drainer = assetsidecar.NewDrainer(catalog.DB.ReaderQueries, storage.NewRepositoryFSFactory(f.access, nil), nil)
	return f
}

// addRepository registers a second active Repository beside the first, on
// the same Storage Location, with its marker and full layout on disk.
func (f *drainFixture) addRepository(name string) storage.Repository {
	f.t.Helper()
	path := filepath.Join(filepath.Dir(f.first.Path), name)
	if err := os.Mkdir(path, 0o755); err != nil {
		f.t.Fatal(err)
	}
	id := uuid.New()
	config := repocfg.NewRepositoryConfig(name)
	config.ID = id.String()
	if err := config.SaveConfigToFile(path); err != nil {
		f.t.Fatal(err)
	}
	if err := layout.Init(path); err != nil {
		f.t.Fatal(err)
	}
	rule, err := pathsemantics.Probe(path)
	if err != nil {
		f.t.Fatal(err)
	}
	now := dbtypes.NewTimestamp(time.Now().UTC())
	created, err := f.catalog.DB.Queries.CreateRepository(context.Background(), repo.CreateRepositoryParams{
		RepoID: id, Name: name, Path: path, Config: *config,
		Role: storagestate.RepoRoleRegular, Reachability: storagestate.RepositoryReachabilityActive, Activity: storagestate.RepositoryActivityIdle,
		CreatedAt: now, UpdatedAt: now, StorageLocationID: f.first.StorageLocationID, DefaultOwnerID: &f.catalog.OwnerID,
		PathCase: rule.Case, PathNormalization: rule.Normalization,
	})
	if err != nil {
		f.t.Fatal(err)
	}
	repository, err := storage.ReadRepository(context.Background(), f.catalog.DB.Queries, created.RepoID)
	if err != nil {
		f.t.Fatal(err)
	}
	return repository
}

func (f *drainFixture) exec(query string, args ...any) {
	f.t.Helper()
	if _, err := f.catalog.DB.SQL.Exec(query, args...); err != nil {
		f.t.Fatal(err)
	}
}

// asset inserts an Asset with fresh content, unrated and not liked.
func (f *drainFixture) asset() (uuid.UUID, assetsidecar.Content) {
	f.t.Helper()
	f.contents++
	content := assetsidecar.Content{HashAlgorithm: assetsidecar.HashAlgorithm, ContentHash: strings.Repeat(string("0123456789abcdef"[f.contents]), 64), Size: int64(1000 + f.contents)}
	contentID, assetID := uuid.New(), uuid.New()
	f.exec(`INSERT INTO content_objects (content_id, hash_algorithm, full_hash, file_size, created_at) VALUES (?, ?, ?, ?, 1)`,
		contentID, content.HashAlgorithm, content.ContentHash, content.Size)
	f.exec(`INSERT INTO assets (asset_id, owner_id, content_id, type, original_filename, mime_type, upload_time, rating, updated_at)
		VALUES (?, ?, ?, 'PHOTO', 'photo.jpg', 'image/jpeg', 1, 0, 1)`, assetID, f.catalog.OwnerID, contentID)
	return assetID, content
}

// entry binds a present file entry at path to the Asset.
func (f *drainFixture) entry(repository storage.Repository, path string, asset uuid.UUID) uuid.UUID {
	f.t.Helper()
	return f.entryIn(repository, path, asset, "present")
}

// entryIn binds a file entry in state at path to the Asset, keyed by the
// Repository's volume rule the way the scan keys it.
func (f *drainFixture) entryIn(repository storage.Repository, path string, asset uuid.UUID, state string) uuid.UUID {
	f.t.Helper()
	id := uuid.New()
	key, parent := f.keys(repository, path)
	f.exec(`INSERT INTO repository_entries (entry_id, repository_id, path, path_key, parent_key, kind, size, mtime_ns,
			stat_checked_ns, state, content_id, asset_id, revision, updated_at, missing_since, trashed_at, trash_id)
		SELECT ?, ?, ?, ?, ?, 'file', 1, 1, 1, ?, content_id, asset_id, 1, 1,
			CASE WHEN ? = 'missing' THEN 1 END, CASE WHEN ? = 'trashed' THEN 1 END, CASE WHEN ? = 'trashed' THEN ? END
		FROM assets WHERE asset_id = ?`,
		id, repository.RepoID, path, key, parent, state, state, state, state, uuid.NewString(), asset)
	return id
}

// move renames an entry to path, keys included.
func (f *drainFixture) move(repository storage.Repository, entry uuid.UUID, path string) {
	f.t.Helper()
	key, parent := f.keys(repository, path)
	f.exec(`UPDATE repository_entries SET path = ?, path_key = ?, parent_key = ? WHERE entry_id = ?`, path, key, parent, entry)
}

func (f *drainFixture) keys(repository storage.Repository, path string) (string, string) {
	f.t.Helper()
	rule := storage.RepositoryVolumeRule(repository)
	key, err := rule.PathKey(path)
	if err != nil {
		f.t.Fatal(err)
	}
	parent := ""
	if index := strings.LastIndexByte(path, '/'); index >= 0 {
		if parent, err = rule.PathKey(path[:index]); err != nil {
			f.t.Fatal(err)
		}
	}
	return key, parent
}

func (f *drainFixture) setFacts(asset uuid.UUID, rating int64, liked bool, userTags ...string) {
	f.t.Helper()
	ctx := context.Background()
	queries := f.catalog.DB.Queries
	if err := queries.UpdateAssetRatingAndLike(ctx, repo.UpdateAssetRatingAndLikeParams{AssetID: asset, Rating: &rating, Liked: liked}); err != nil {
		f.t.Fatal(err)
	}
	f.exec(`DELETE FROM asset_tags WHERE asset_id = ? AND source = 'user'`, asset)
	for _, name := range userTags {
		tag, err := queries.GetTagByName(ctx, name)
		if err != nil {
			tag, err = queries.CreateTag(ctx, repo.CreateTagParams{TagName: name})
		}
		if err != nil {
			f.t.Fatal(err)
		}
		if err := queries.AddTagToAsset(ctx, repo.AddTagToAssetParams{AssetID: asset, TagID: tag.TagID, Confidence: 1, Source: "user"}); err != nil {
			f.t.Fatal(err)
		}
	}
}

// publish runs one drain pass without acknowledging it.
func (f *drainFixture) publish() assetsidecar.Batch {
	f.t.Helper()
	batch, err := f.drainer.Publish(context.Background(), assetsidecar.DefaultBatchSize)
	if err != nil {
		f.t.Fatal(err)
	}
	return batch
}

// acknowledge records a pass the way the commit coordinator does: in one
// writer transaction, after every handle of the pass has closed.
func (f *drainFixture) acknowledge(batch assetsidecar.Batch) {
	f.t.Helper()
	err := f.catalog.DB.WithTx(context.Background(), catalogtx.OperationBackgroundCommitBatch, func(_ *sql.Tx, queries *repo.Queries) error {
		return assetsidecar.AcknowledgeTx(context.Background(), queries, batch, time.Now())
	})
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *drainFixture) drain() assetsidecar.Batch {
	f.t.Helper()
	batch := f.publish()
	f.acknowledge(batch)
	return batch
}

func (f *drainFixture) due() bool {
	f.t.Helper()
	due, err := assetsidecar.Due(context.Background(), f.catalog.DB.ReaderQueries, time.Now())
	if err != nil {
		f.t.Fatal(err)
	}
	return due
}

// queued reports an Asset whose current revision is not yet published.
func (f *drainFixture) queued(asset uuid.UUID) bool {
	f.t.Helper()
	var pending bool
	if err := f.catalog.DB.SQL.QueryRow(`SELECT applied_revision < revision FROM asset_sidecar_outbox WHERE asset_id = ?`, asset).Scan(&pending); err != nil {
		f.t.Fatal(err)
	}
	return pending
}

func (f *drainFixture) factsUpdatedAt(asset uuid.UUID) time.Time {
	f.t.Helper()
	var micros int64
	if err := f.catalog.DB.SQL.QueryRow(`SELECT updated_at FROM asset_sidecar_outbox WHERE asset_id = ?`, asset).Scan(&micros); err != nil {
		f.t.Fatal(err)
	}
	return time.UnixMicro(micros).UTC()
}

func (f *drainFixture) skip(entry uuid.UUID) string {
	f.t.Helper()
	var skip sql.NullString
	if err := f.catalog.DB.SQL.QueryRow(`SELECT skip FROM asset_sidecar_entries WHERE entry_id = ?`, entry).Scan(&skip); err != nil {
		f.t.Fatal(err)
	}
	return skip.String
}

// sidecarBytes reads an entry's sidecar from disk; nil when it has none.
func sidecarBytes(t *testing.T, repository storage.Repository, entry string) []byte {
	t.Helper()
	data, err := os.ReadFile(sidecarOnDisk(t, repository.Path, entry))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func parseSidecar(t *testing.T, data []byte) assetsidecar.Record {
	t.Helper()
	record, err := assetsidecar.Parse(data)
	if err != nil {
		t.Fatalf("sidecar does not parse: %v\n%s", err, data)
	}
	return record
}

// One pass writes the Asset's current facts, bound to its content and to
// the time the facts changed, to every present entry: two paths in one
// Repository and a copy in another get the same bytes. Derived tags are not
// facts. The Asset is then published and no longer due.
func TestDrainWritesTheFactsToEveryPresentEntryOfTheAsset(t *testing.T) {
	f := newDrainFixture(t)
	asset, content := f.asset()
	f.entry(f.first, "Trips/one.jpg", asset)
	f.entry(f.first, "Copies/one copy.jpg", asset)
	f.entry(f.second, "Trips/one.jpg", asset)
	f.setFacts(asset, 4, true, "sunset", "family")
	derived, err := f.catalog.DB.Queries.CreateTag(context.Background(), repo.CreateTagParams{TagName: "dog"})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.catalog.DB.Queries.AddTagToAsset(context.Background(), repo.AddTagToAssetParams{AssetID: asset, TagID: derived.TagID, Confidence: 0.9, Source: "ai"}); err != nil {
		t.Fatal(err)
	}
	if !f.due() {
		t.Fatal("a queued Asset with present entries is not due")
	}

	f.drain()

	want := sidecarBytes(t, f.first, "Trips/one.jpg")
	if want == nil {
		t.Fatal("no sidecar was written for the first entry")
	}
	record := parseSidecar(t, want)
	if record.Content != content || record.Rating == nil || *record.Rating != 4 || !record.Liked ||
		strings.Join(record.Tags, ",") != "family,sunset" || !record.UpdatedAt.Equal(f.factsUpdatedAt(asset)) {
		t.Fatalf("sidecar = %+v, want content %+v, rating 4, liked, family,sunset, updated_at %s", record, content, f.factsUpdatedAt(asset))
	}
	for _, other := range []struct {
		repository storage.Repository
		path       string
	}{{f.first, "Copies/one copy.jpg"}, {f.second, "Trips/one.jpg"}} {
		if got := sidecarBytes(t, other.repository, other.path); string(got) != string(want) {
			t.Errorf("duplicate entry %s in %s has\n%s\nwant the same bytes\n%s", other.path, other.repository.Name, got, want)
		}
	}
	if f.queued(asset) || f.due() {
		t.Fatal("a fully published Asset is still queued or due")
	}
}

// The drain removes the sidecar an entry renamed away from its old path left
// there, the sidecar of an entry the catalog deletes, and every sidecar of
// an Asset whose facts are now empty. A missing file may come back, so its
// entry keeps a sidecar with the current facts until the entry is deleted.
// Removing the last sidecar of a directory prunes it, and a Write into the
// same mirror directory later in the same pass still lands, because the pass
// handles one Asset at a time.
func TestDrainRemovesTheSidecarsOfGoneEntriesAndOfEmptyFacts(t *testing.T) {
	f := newDrainFixture(t)
	asset, _ := f.asset()
	kept := f.entry(f.first, "Album/kept.jpg", asset)
	missing := f.entry(f.first, "Album/missing.jpg", asset)
	renamed := f.entry(f.first, "Album/old name.jpg", asset)
	f.setFacts(asset, 3, false)
	f.drain()
	for _, path := range []string{"Album/kept.jpg", "Album/missing.jpg", "Album/old name.jpg"} {
		if sidecarBytes(t, f.first, path) == nil {
			t.Fatalf("setup: %s has no sidecar", path)
		}
	}

	f.exec(`UPDATE repository_entries SET state = 'missing', missing_since = 1 WHERE entry_id = ?`, missing)
	f.move(f.first, renamed, "Album/new name.jpg")
	f.setFacts(asset, 5, false)
	f.drain()
	if sidecarBytes(t, f.first, "Album/old name.jpg") != nil {
		t.Error("a renamed entry left its sidecar at the old path")
	}
	for _, path := range []string{"Album/kept.jpg", "Album/new name.jpg", "Album/missing.jpg"} {
		if record := parseSidecar(t, sidecarBytes(t, f.first, path)); record.Rating == nil || *record.Rating != 5 {
			t.Errorf("%s = %+v, want rating 5", path, record)
		}
	}
	f.exec(`DELETE FROM repository_entries WHERE entry_id = ?`, missing)
	if batch := f.drain(); len(batch.Removals) != 1 {
		t.Fatalf("the pass after the delete removed %+v, want the deleted entry's sidecar", batch.Removals)
	}
	if sidecarBytes(t, f.first, "Album/missing.jpg") != nil {
		t.Error("a deleted entry kept its sidecar")
	}

	// Facts cleared on one Asset and set on another whose entry shares the
	// mirror directory, drained in one pass.
	neighbour, _ := f.asset()
	f.entry(f.first, "Album/neighbour.jpg", neighbour)
	f.setFacts(asset, 0, false)
	f.setFacts(neighbour, 0, true)
	if batch := f.drain(); len(batch.Assets) != 2 {
		t.Fatalf("the pass published %d Assets, want both", len(batch.Assets))
	}
	for _, path := range []string{"Album/kept.jpg", "Album/new name.jpg"} {
		if sidecarBytes(t, f.first, path) != nil {
			t.Errorf("%s kept its sidecar after the facts were cleared", path)
		}
	}
	if sidecarBytes(t, f.first, "Album/neighbour.jpg") == nil {
		t.Error("a Write into a mirror directory the same pass emptied did not land")
	}
	f.setFacts(neighbour, 0, false)
	f.drain()
	left, err := os.ReadDir(onDisk(t, f.first.Path, layout.AssetSidecarDir()))
	if err != nil || len(left) != 0 {
		t.Fatalf("user/assets/ after every sidecar was removed = %v, %v; want empty", left, err)
	}
	if f.queued(asset) || f.queued(neighbour) || f.skip(kept) != "" {
		t.Fatal("a drained Asset is still queued, or a removal was recorded as a skip")
	}
}

// A sidecar that cannot exist is a skip recorded per entry in the catalog,
// and the Asset is still published. A name over the portable limit holds
// until the path changes; an obstruction is tried again on the Asset's next
// drain and clears once the path is free.
func TestDrainRecordsEachSkipInTheCatalog(t *testing.T) {
	f := newDrainFixture(t)
	asset, _ := f.asset()
	longName := strings.Repeat("n", layout.MaxNameBytes-len(".jpg")) + ".jpg"
	tooLong := f.entry(f.first, "Long/"+longName, asset)
	obstructed := f.entry(f.first, "Blocked/photo.jpg", asset)
	written := f.entry(f.first, "Fine/photo.jpg", asset)
	blocker := sidecarOnDisk(t, f.first.Path, "Blocked/photo.jpg")
	if err := os.MkdirAll(blocker, 0o755); err != nil {
		t.Fatal(err)
	}
	f.setFacts(asset, 2, true, "kept")

	f.drain()
	if got := f.skip(tooLong); got != string(assetsidecar.SkipNameTooLong) {
		t.Errorf("long name recorded skip %q, want %q", got, assetsidecar.SkipNameTooLong)
	}
	if got := f.skip(obstructed); got != string(assetsidecar.SkipPathObstructed) {
		t.Errorf("obstructed path recorded skip %q, want %q", got, assetsidecar.SkipPathObstructed)
	}
	if f.skip(written) != "" || sidecarBytes(t, f.first, "Fine/photo.jpg") == nil {
		t.Error("the free entry was not written")
	}
	if info, err := os.Stat(blocker); err != nil || !info.IsDir() {
		t.Fatalf("the drain touched what obstructs the sidecar path: %v, %v", info, err)
	}
	if f.queued(asset) {
		t.Fatal("skips kept the Asset queued; they are outcomes, not failures")
	}

	// The next drain of the Asset tries the obstruction again.
	if err := os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	f.setFacts(asset, 3, true, "kept")
	f.drain()
	if got := f.skip(obstructed); got != "" {
		t.Errorf("the freed path still records skip %q", got)
	}
	if record := parseSidecar(t, sidecarBytes(t, f.first, "Blocked/photo.jpg")); record.Rating == nil || *record.Rating != 3 {
		t.Errorf("freed path = %+v, want rating 3", record)
	}
	if got := f.skip(tooLong); got != string(assetsidecar.SkipNameTooLong) {
		t.Errorf("long name at an unchanged path recorded %q, want %q", got, assetsidecar.SkipNameTooLong)
	}

	// A rename to a shorter name is a new path, decided again.
	f.move(f.first, tooLong, "Long/short.jpg")
	f.setFacts(asset, 4, true, "kept")
	f.drain()
	if got := f.skip(tooLong); got != "" || sidecarBytes(t, f.first, "Long/short.jpg") == nil {
		t.Errorf("the renamed entry recorded %q and no sidecar; want it written", got)
	}
}

// While a Repository is offline, busy, or not writable, nothing is
// acknowledged and the Asset stays queued: offline waits for the Repository
// without a pass, busy and failing Repositories are retried after a wait.
func TestDrainKeepsTheAssetQueuedWhileItsRepositoryIsUnavailable(t *testing.T) {
	t.Run("offline", func(t *testing.T) {
		f := newDrainFixture(t)
		asset, _ := f.asset()
		f.entry(f.second, "photo.jpg", asset)
		f.setFacts(asset, 4, false)
		f.exec(`UPDATE repositories SET reachability = 'offline' WHERE repo_id = ?`, f.second.RepoID)
		if f.due() {
			t.Fatal("an Asset whose only entry is offline is due; the scheduler would run empty passes")
		}
		f.drain()
		if !f.queued(asset) || sidecarBytes(t, f.second, "photo.jpg") != nil {
			t.Fatal("an offline Repository's Asset was acknowledged or written")
		}
		f.exec(`UPDATE repositories SET reachability = 'active' WHERE repo_id = ?`, f.second.RepoID)
		if !f.due() {
			t.Fatal("the Asset is not due once its Repository is back")
		}
		f.drain()
		if f.queued(asset) || sidecarBytes(t, f.second, "photo.jpg") == nil {
			t.Fatal("the reconnected Repository did not get its sidecar")
		}
	})
	t.Run("offline copy", func(t *testing.T) {
		// An online entry is written at once; the Asset waits only for the
		// entry that is away.
		f := newDrainFixture(t)
		asset, _ := f.asset()
		f.entry(f.first, "photo.jpg", asset)
		f.entry(f.second, "photo.jpg", asset)
		f.setFacts(asset, 4, false)
		f.exec(`UPDATE repositories SET reachability = 'offline' WHERE repo_id = ?`, f.second.RepoID)
		f.drain()
		if sidecarBytes(t, f.first, "photo.jpg") == nil {
			t.Fatal("the online entry waited for its offline copy")
		}
		if !f.queued(asset) || f.due() {
			t.Fatal("the Asset must stay queued for its offline copy without being due")
		}
		// The pass never tried the offline copy, so no retry wait delays it
		// once the Repository is back.
		f.exec(`UPDATE repositories SET reachability = 'active' WHERE repo_id = ?`, f.second.RepoID)
		if !f.due() {
			t.Fatal("the reconnected copy waits out a retry the offline Repository should never have earned")
		}
		f.drain()
		if f.queued(asset) || sidecarBytes(t, f.second, "photo.jpg") == nil {
			t.Fatal("the reconnected copy did not get its sidecar")
		}
	})
	t.Run("busy", func(t *testing.T) {
		f := newDrainFixture(t)
		asset, _ := f.asset()
		f.entry(f.first, "photo.jpg", asset)
		f.setFacts(asset, 4, false)
		barrier := f.access.EnterMaintenance(f.first.RepoID)
		batch := f.drain()
		barrier.Leave()
		if len(batch.Assets) != 1 || batch.Assets[0].RetryAfter != assetsidecar.BusyRetry {
			t.Fatalf("busy pass = %+v, want one Asset retried after %s", batch, assetsidecar.BusyRetry)
		}
		if !f.queued(asset) || sidecarBytes(t, f.first, "photo.jpg") != nil {
			t.Fatal("a busy Repository's Asset was acknowledged or written")
		}
		if f.due() {
			t.Fatal("a deferred Asset is due before its retry time")
		}
		f.exec(`UPDATE asset_sidecar_outbox SET retry_after = 1 WHERE asset_id = ?`, asset)
		f.drain()
		if f.queued(asset) || sidecarBytes(t, f.first, "photo.jpg") == nil {
			t.Fatal("the Asset was not published once the retry fell due")
		}
	})
	t.Run("not writable", func(t *testing.T) {
		f := newDrainFixture(t)
		asset, _ := f.asset()
		f.entry(f.first, "photo.jpg", asset)
		f.setFacts(asset, 4, false)
		// A regular file where the mirror directory belongs makes every write
		// under it fail on every OS and for every user, which POSIX directory
		// permissions do not (Windows ignores them and root writes through
		// them). The mirror root is not part of the obstruction check, so the
		// failure is an ordinary write error, as on a read-only Repository.
		mirror := onDisk(t, f.first.Path, layout.AssetSidecarDir())
		if err := os.RemoveAll(mirror); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(mirror, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		batch := f.drain()
		if len(batch.Assets) != 1 || batch.Assets[0].RetryAfter != assetsidecar.FailureRetry {
			t.Fatalf("unwritable pass = %+v, want one Asset retried after %s", batch, assetsidecar.FailureRetry)
		}
		if !f.queued(asset) {
			t.Fatal("an unwritable Repository's Asset was acknowledged")
		}
		// A new change is due at once, whatever the deferral.
		f.setFacts(asset, 5, false)
		if !f.due() {
			t.Fatal("a change after a failed pass is not due")
		}
	})
}

// At least once: a pass whose acknowledgement was lost runs again and
// rewrites exactly the same bytes, because the sidecar's updated_at is the
// time the facts changed, not the time of the pass.
func TestDrainRepeatedPassRewritesTheSameBytes(t *testing.T) {
	f := newDrainFixture(t)
	asset, _ := f.asset()
	f.entry(f.first, "photo.jpg", asset)
	f.setFacts(asset, 4, true, "family")
	f.publish() // written, never acknowledged
	first := sidecarBytes(t, f.first, "photo.jpg")
	if first == nil || !f.queued(asset) {
		t.Fatal("setup: the unacknowledged pass wrote nothing or acknowledged")
	}
	time.Sleep(2 * time.Millisecond) // a later pass, at a later wall-clock time
	f.drain()
	if again := sidecarBytes(t, f.first, "photo.jpg"); string(again) != string(first) {
		t.Fatalf("the repeated pass wrote\n%s\nwant the same bytes\n%s", again, first)
	}
	if f.queued(asset) {
		t.Fatal("the repeated pass did not acknowledge")
	}
}

// A fact that changes while a pass runs is not acknowledged away: the pass's
// revision no longer matches, the Asset stays queued and due, and the next
// pass writes the newer fact.
func TestDrainDoesNotAcknowledgeARevisionWrittenDuringThePass(t *testing.T) {
	f := newDrainFixture(t)
	asset, _ := f.asset()
	f.entry(f.first, "photo.jpg", asset)
	f.setFacts(asset, 2, false)
	batch := f.publish()
	f.setFacts(asset, 5, false) // after the files were written, before the commit
	f.acknowledge(batch)
	if !f.queued(asset) || !f.due() {
		t.Fatal("the newer revision was acknowledged away by the older pass")
	}
	f.drain()
	if record := parseSidecar(t, sidecarBytes(t, f.first, "photo.jpg")); record.Rating == nil || *record.Rating != 5 {
		t.Fatalf("sidecar after the next pass = %+v, want rating 5", record)
	}
	if f.queued(asset) {
		t.Fatal("the newer revision was never acknowledged")
	}
}

// Passes started together while the facts keep changing, each acknowledged
// as the coordinator would, converge: once the writes stop, one more pass
// leaves every entry holding the last facts and nothing queued. Run with
// -race, this is also the drain's concurrency check.
func TestConcurrentPassesConvergeOnTheLastFacts(t *testing.T) {
	f := newDrainFixture(t)
	var assets []uuid.UUID
	for i := 0; i < 4; i++ {
		asset, _ := f.asset()
		f.entry(f.first, "Shared/"+asset.String()+".jpg", asset)
		f.entry(f.second, "Shared/"+asset.String()+".jpg", asset)
		assets = append(assets, asset)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 3)
	for i := 0; i < 3; i++ {
		go func() {
			for ctx.Err() == nil {
				batch, err := f.drainer.Publish(ctx, 2)
				if err != nil {
					if ctx.Err() != nil {
						break
					}
					done <- err
					return
				}
				if err := f.catalog.DB.WithTx(context.Background(), catalogtx.OperationBackgroundCommitBatch, func(_ *sql.Tx, queries *repo.Queries) error {
					return assetsidecar.AcknowledgeTx(context.Background(), queries, batch, time.Now())
				}); err != nil {
					done <- err
					return
				}
			}
			done <- nil
		}()
	}
	for round := int64(1); round <= 5; round++ {
		for i, asset := range assets {
			f.setFacts(asset, round, (int(round)+i)%2 == 0, "round")
		}
	}
	cancel()
	for i := 0; i < 3; i++ {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	for f.due() {
		f.drain()
	}
	for _, asset := range assets {
		if f.queued(asset) {
			t.Errorf("asset %s is still queued after the last pass", asset)
		}
		name := "Shared/" + asset.String() + ".jpg"
		first := sidecarBytes(t, f.first, name)
		if second := sidecarBytes(t, f.second, name); string(first) != string(second) {
			t.Errorf("the two entries of %s disagree:\n%s\n%s", asset, first, second)
		}
		if record := parseSidecar(t, first); record.Rating == nil || *record.Rating != 5 || !record.UpdatedAt.Equal(f.factsUpdatedAt(asset)) {
			t.Errorf("asset %s sidecar = %+v, want the last round's facts", asset, record)
		}
	}
}

func (f *drainFixture) removals() int {
	f.t.Helper()
	var count int
	if err := f.catalog.DB.SQL.QueryRow(`SELECT count(*) FROM asset_sidecar_removals`).Scan(&count); err != nil {
		f.t.Fatal(err)
	}
	return count
}

// A sidecar at a path another entry holds is that entry's: the drain never
// removes or overwrites it on behalf of a missing entry, a rename's old
// path, or a deleted entry. A trashed entry holds its path until purge, and
// a live entry holds it against a trashed one.
func TestDrainLeavesTheSidecarOfAPathAnotherEntryHolds(t *testing.T) {
	f := newDrainFixture(t)
	gone, _ := f.asset()
	holder, _ := f.asset()

	// A file replaced in place: the old Asset keeps a missing entry at the
	// path the new content's present entry now holds.
	f.entry(f.first, "replaced.jpg", holder)
	f.setFacts(holder, 5, false)
	f.drain()
	missing := f.entryIn(f.first, "replaced.jpg", gone, "missing")
	// A trashed entry's sidecar, and an entry renamed away from that path.
	trashed := f.entryIn(f.first, "held/old.jpg", holder, "trashed")
	f.writeSidecarFor(f.first, "held/old.jpg", holder)
	renamed := f.entry(f.first, "elsewhere/old.jpg", gone)
	f.setFacts(gone, 2, false)
	f.drain()
	f.move(f.first, renamed, "elsewhere/new.jpg")
	f.exec(`UPDATE asset_sidecar_entries SET path = 'held/old.jpg' WHERE entry_id = ?`, renamed)
	f.setFacts(gone, 3, false)
	f.drain()

	if record := parseSidecar(t, sidecarBytes(t, f.first, "replaced.jpg")); record.Rating == nil || *record.Rating != 5 {
		t.Fatalf("the present entry's sidecar = %+v; a missing entry at its path overwrote it", record)
	}
	if record := parseSidecar(t, sidecarBytes(t, f.first, "held/old.jpg")); record.Rating == nil || *record.Rating != 5 {
		t.Fatalf("the trashed entry's sidecar = %+v; a rename's old path removed it", record)
	}
	if f.queued(gone) {
		t.Fatal("an Asset whose entries are all reached stays queued")
	}

	// Deleting the missing entry queues its path, which the present entry
	// holds: the removal is dropped and the sidecar stays.
	f.exec(`DELETE FROM repository_entries WHERE entry_id = ?`, missing)
	f.drain()
	if sidecarBytes(t, f.first, "replaced.jpg") == nil || f.removals() != 0 {
		t.Fatalf("a removal at a held path removed the sidecar or stayed queued (%d)", f.removals())
	}

	// A purge of the trashed entry removes its sidecar once nothing else
	// holds the path.
	f.exec(`DELETE FROM repository_entries WHERE entry_id = ?`, trashed)
	f.drain()
	if sidecarBytes(t, f.first, "held/old.jpg") != nil || f.removals() != 0 {
		t.Fatalf("the purged entry's sidecar stayed, or its removal did (%d)", f.removals())
	}
}

// writeSidecarFor writes the Asset's current facts at path, as a drain did
// before the entry was trashed.
func (f *drainFixture) writeSidecarFor(repository storage.Repository, path string, asset uuid.UUID) {
	f.t.Helper()
	data := sidecarBytes(f.t, repository, "replaced.jpg")
	target := sidecarOnDisk(f.t, repository.Path, path)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(target, data, 0o644); err != nil {
		f.t.Fatal(err)
	}
}

// A removal waits for its Repository like a write: offline is not due,
// busy is retried after BusyRetry, and a removal queued again for the path
// while a pass ran is not forgotten by that pass.
func TestDrainDefersARemovalWhileItsRepositoryIsUnavailable(t *testing.T) {
	f := newDrainFixture(t)
	asset, _ := f.asset()
	entry := f.entry(f.first, "photo.jpg", asset)
	f.setFacts(asset, 4, false)
	f.drain()
	f.exec(`DELETE FROM repository_entries WHERE entry_id = ?`, entry)

	f.exec(`UPDATE repositories SET reachability = 'offline' WHERE repo_id = ?`, f.first.RepoID)
	if f.due() {
		t.Fatal("a removal in an offline Repository is due")
	}
	f.exec(`UPDATE repositories SET reachability = 'active' WHERE repo_id = ?`, f.first.RepoID)
	if !f.due() {
		t.Fatal("a removal is not due once its Repository is back")
	}

	barrier := f.access.EnterMaintenance(f.first.RepoID)
	batch := f.drain()
	barrier.Leave()
	if len(batch.Removals) != 1 || batch.Removals[0].RetryAfter != assetsidecar.BusyRetry {
		t.Fatalf("busy pass = %+v, want one removal retried after %s", batch.Removals, assetsidecar.BusyRetry)
	}
	if sidecarBytes(t, f.first, "photo.jpg") == nil || f.removals() != 1 || f.due() {
		t.Fatal("a busy Repository's removal ran, was forgotten, or is due before its retry")
	}

	f.exec(`UPDATE asset_sidecar_removals SET retry_after = 1`)
	batch = f.publish()
	// The path is queued again while the pass runs.
	f.exec(`UPDATE asset_sidecar_removals SET updated_at = updated_at + 1`)
	f.acknowledge(batch)
	if sidecarBytes(t, f.first, "photo.jpg") != nil || f.removals() != 1 {
		t.Fatalf("the pass did not remove the sidecar, or forgot a removal queued during it (%d)", f.removals())
	}
	f.drain()
	if f.removals() != 0 {
		t.Fatal("the requeued removal was not completed")
	}
}
