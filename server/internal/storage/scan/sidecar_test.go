package scan

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"server/internal/catalog/catalogtx"
	"server/internal/catalog/repo"
	"server/internal/storage"
	"server/internal/storage/assetsidecar"
	"server/internal/storage/layout"
)

// facts is what a test reads back from the catalog for one Asset.
type facts struct {
	Rating *int64
	Liked  bool
	Tags   string
}

func (f facts) String() string {
	rating := "null"
	if f.Rating != nil {
		rating = strconv.FormatInt(*f.Rating, 10)
	}
	return fmt.Sprintf("{rating %s, liked %t, tags %q}", rating, f.Liked, f.Tags)
}

// stars is a sidecar rating.
func stars(value int) *int { return &value }

func ratingOf(value int) *int64 {
	rating := int64(value)
	return &rating
}

func (f *fixture) facts(assetID uuid.UUID) facts {
	f.t.Helper()
	var got facts
	if err := f.database.ReaderSQL.QueryRowContext(f.ctx, `
		SELECT asset.rating, asset.liked, COALESCE((
			SELECT group_concat(name, ',') FROM (
				SELECT tag.tag_name AS name FROM asset_tags assigned
				JOIN tags tag ON tag.tag_id = assigned.tag_id
				WHERE assigned.asset_id = asset.asset_id AND assigned.source = 'user'
				ORDER BY tag.tag_name)), '')
		FROM assets asset WHERE asset.asset_id = ?`, assetID).Scan(&got.Rating, &got.Liked, &got.Tags); err != nil {
		f.t.Fatal(err)
	}
	return got
}

func (f *fixture) assetAt(repository storage.Repository, relative string) uuid.UUID {
	f.t.Helper()
	row := f.mustEntry(repository, relative, StatePresent)
	if !row.AssetID.Valid {
		f.t.Fatalf("%s is bound to no Asset", relative)
	}
	return row.AssetID.UUID
}

// content is the identity a file's sidecar is bound to.
func (f *fixture) content(repository storage.Repository, relative string) assetsidecar.Content {
	f.t.Helper()
	info, err := os.Stat(f.path(repository, relative))
	if err != nil {
		f.t.Fatal(err)
	}
	return assetsidecar.Content{HashAlgorithm: assetsidecar.HashAlgorithm, ContentHash: fileHash(f.t, f.path(repository, relative)), Size: info.Size()}
}

// writeSidecar leaves the sidecar an earlier catalog's drain wrote for the
// entry at relative.
func (f *fixture) writeSidecar(repository storage.Repository, relative string, content assetsidecar.Content, carried assetsidecar.Facts, updatedAt time.Time) {
	f.t.Helper()
	files, err := f.files.OpenContext(f.ctx, repository)
	if err != nil {
		f.t.Fatal(err)
	}
	defer files.Close()
	entry, err := layout.ParseMedia(relative)
	if err != nil {
		f.t.Fatal(err)
	}
	if skip, err := assetsidecar.Write(files, entry, assetsidecar.Record{Content: content, Facts: carried, UpdatedAt: updatedAt}); err != nil || skip != "" {
		f.t.Fatalf("write sidecar of %s: skip %q, %v", relative, skip, err)
	}
}

// sidecarPath is the host path of an entry's sidecar.
func (f *fixture) sidecarPath(repository storage.Repository, relative string) string {
	f.t.Helper()
	entry, err := layout.ParseMedia(relative)
	if err != nil {
		f.t.Fatal(err)
	}
	sidecar, err := layout.AssetSidecar(entry)
	if err != nil {
		f.t.Fatal(err)
	}
	return filepath.Join(f.repos[repository.RepoID], filepath.FromSlash(sidecar.String()))
}

func (f *fixture) sidecarBytes(repository storage.Repository, relative string) []byte {
	f.t.Helper()
	data, err := os.ReadFile(f.sidecarPath(repository, relative))
	if err != nil {
		f.t.Fatal(err)
	}
	return data
}

func (f *fixture) sidecar(repository storage.Repository, relative string) assetsidecar.Record {
	f.t.Helper()
	record, err := assetsidecar.Parse(f.sidecarBytes(repository, relative))
	if err != nil {
		f.t.Fatal(err)
	}
	return record
}

// drain runs one sidecar drain pass and acknowledges it the way the commit
// coordinator does.
func (f *fixture) drain() assetsidecar.Batch {
	f.t.Helper()
	batch, err := assetsidecar.NewDrainer(f.database.ReaderQueries, f.files, nil).Publish(f.ctx, assetsidecar.DefaultBatchSize)
	if err != nil {
		f.t.Fatal(err)
	}
	if err := f.database.WithTx(f.ctx, catalogtx.OperationBackgroundCommitBatch, func(_ *sql.Tx, queries *repo.Queries) error {
		return assetsidecar.AcknowledgeTx(f.ctx, queries, batch, time.Now())
	}); err != nil {
		f.t.Fatal(err)
	}
	return batch
}

// outboxTime is the facts time the outbox holds for an Asset.
func (f *fixture) outboxTime(assetID uuid.UUID) (time.Time, bool) {
	f.t.Helper()
	var micros int64
	err := f.database.ReaderSQL.QueryRowContext(f.ctx, `SELECT updated_at FROM asset_sidecar_outbox WHERE asset_id = ?`, assetID).Scan(&micros)
	if err == sql.ErrNoRows {
		return time.Time{}, false
	}
	if err != nil {
		f.t.Fatal(err)
	}
	return time.UnixMicro(micros).UTC(), true
}

func (f *fixture) indexAndHash(repository storage.Repository) {
	f.t.Helper()
	f.scan(repository)
	f.hash(repository)
}

// A fresh catalog's scan creates the Asset for an entry and restores the
// facts of the entry's sidecar: rating, liked, and the user tags, each tag
// resolved to a tags row, created when the catalog has none by that name. A
// tag the catalog already has is reused.
func TestScanRestoresTheSidecarFactsOfTheAssetItCreates(t *testing.T) {
	f := newFixture(t, 0)
	if _, err := f.database.Queries.CreateTag(f.ctx, repo.CreateTagParams{TagName: "known", IsAiGenerated: true}); err != nil {
		t.Fatal(err)
	}
	f.write(f.primary, "trips/a.jpg", "photo a")
	carried := assetsidecar.Facts{Rating: stars(4), Liked: true, Tags: []string{"known", "new one"}}
	f.writeSidecar(f.primary, "trips/a.jpg", f.content(f.primary, "trips/a.jpg"), carried, time.Date(2026, 11, 2, 3, 4, 5, 678901000, time.UTC))

	f.indexAndHash(f.primary)

	assetID := f.assetAt(f.primary, "trips/a.jpg")
	if got, want := f.facts(assetID), (facts{Rating: ratingOf(4), Liked: true, Tags: "known,new one"}); !sameFacts(got, want) {
		t.Fatalf("restored facts = %+v, want %s", got, want)
	}
	var tags []struct {
		name string
		ai   bool
	}
	rows, err := f.database.ReaderSQL.QueryContext(f.ctx, `SELECT tag_name, is_ai_generated FROM tags ORDER BY tag_name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var tag struct {
			name string
			ai   bool
		}
		if err := rows.Scan(&tag.name, &tag.ai); err != nil {
			t.Fatal(err)
		}
		tags = append(tags, tag)
	}
	if len(tags) != 2 || tags[0].name != "known" || !tags[0].ai || tags[1].name != "new one" || tags[1].ai {
		t.Fatalf("tags rows = %+v, want the known tag reused and \"new one\" created as a user tag", tags)
	}
}

// The restore is an update, so the triggers queue the Asset with now as the
// facts time. The sidecar's own time is carried into the outbox in the same
// transaction, so the first drain after the restore rewrites the sidecar
// byte for byte, and so does every later pass.
func TestARestoredSidecarDrainsToTheSameBytes(t *testing.T) {
	f := newFixture(t, 0)
	f.write(f.primary, "a.jpg", "photo a")
	updatedAt := time.Date(2026, 10, 9, 8, 7, 6, 543210000, time.UTC)
	f.writeSidecar(f.primary, "a.jpg", f.content(f.primary, "a.jpg"), assetsidecar.Facts{Rating: stars(2), Tags: []string{"z", "a"}}, updatedAt)
	original := f.sidecarBytes(f.primary, "a.jpg")

	f.indexAndHash(f.primary)

	assetID := f.assetAt(f.primary, "a.jpg")
	if got, ok := f.outboxTime(assetID); !ok || !got.Equal(updatedAt) {
		t.Fatalf("outbox facts time = %s (queued %t), want the sidecar's %s", got, ok, updatedAt)
	}
	for pass := 1; pass <= 2; pass++ {
		if batch := f.drain(); pass == 1 && len(batch.Assets) != 1 {
			t.Fatalf("the first drain after the restore published %d Assets, want 1", len(batch.Assets))
		}
		if got := f.sidecarBytes(f.primary, "a.jpg"); string(got) != string(original) {
			t.Fatalf("drain pass %d rewrote the sidecar as\n%s\nwant the restored bytes\n%s", pass, got, original)
		}
	}
}

// A sidecar left over from other bytes at the same path (a replaced file)
// never applies: the content hash or the size differs.
func TestScanIgnoresASidecarWrittenForOtherContent(t *testing.T) {
	f := newFixture(t, 0)
	f.write(f.primary, "hash.jpg", "the new bytes")
	f.write(f.primary, "size.jpg", "same hash claim")
	other := f.content(f.primary, "hash.jpg")
	other.ContentHash = strings.Repeat("0", 64)
	f.writeSidecar(f.primary, "hash.jpg", other, assetsidecar.Facts{Rating: stars(5), Liked: true, Tags: []string{"old"}}, time.Now())
	resized := f.content(f.primary, "size.jpg")
	resized.Size++
	f.writeSidecar(f.primary, "size.jpg", resized, assetsidecar.Facts{Rating: stars(5), Liked: true, Tags: []string{"old"}}, time.Now())

	f.indexAndHash(f.primary)

	for _, relative := range []string{"hash.jpg", "size.jpg"} {
		assetID := f.assetAt(f.primary, relative)
		if got := f.facts(assetID); !sameFacts(got, facts{Rating: ratingOf(0)}) {
			t.Fatalf("%s took facts %s from a sidecar of other content", relative, got)
		}
		if _, queued := f.outboxTime(assetID); queued {
			t.Fatalf("%s was queued for a drain by a sidecar it ignored", relative)
		}
	}
}

// Once the catalog holds facts of its own for an Asset, they win over an
// entry's sidecar: a new copy of the file carrying other facts changes
// nothing, and the next drain overwrites the copy's sidecar with the
// catalog's facts and time.
func TestCatalogFactsWinOverASidecarAndTheNextDrainOverwritesIt(t *testing.T) {
	f := newFixture(t, 0)
	f.write(f.primary, "a.jpg", "photo a")
	f.indexAndHash(f.primary)
	assetID := f.assetAt(f.primary, "a.jpg")
	if err := f.database.Queries.UpdateAssetRatingAndLike(f.ctx, repo.UpdateAssetRatingAndLikeParams{Rating: ratingOf(3), Liked: false, AssetID: assetID}); err != nil {
		t.Fatal(err)
	}
	f.drain()
	catalogTime, _ := f.outboxTime(assetID)

	f.write(f.primary, "copy/a.jpg", "photo a")
	f.writeSidecar(f.primary, "copy/a.jpg", f.content(f.primary, "copy/a.jpg"),
		assetsidecar.Facts{Rating: stars(5), Liked: true, Tags: []string{"elsewhere"}}, catalogTime.Add(time.Hour))
	f.indexAndHash(f.primary)

	if got := f.assetAt(f.primary, "copy/a.jpg"); got != assetID {
		t.Fatalf("the copy is bound to %s, want the existing Asset %s", got, assetID)
	}
	if got := f.facts(assetID); !sameFacts(got, facts{Rating: ratingOf(3)}) {
		t.Fatalf("facts after the copy's scan = %s, want the catalog's rating 3 alone", got)
	}
	f.drain()
	written := f.sidecar(f.primary, "copy/a.jpg")
	if written.Rating == nil || *written.Rating != 3 || written.Liked || len(written.Tags) != 0 || !written.UpdatedAt.Equal(catalogTime) {
		t.Fatalf("the copy's sidecar after the drain = %+v, want the catalog's facts at %s", written, catalogTime)
	}
}

// Two entries of one new Asset whose sidecars disagree: the newer updated_at
// wins, whichever entry the scan binds first, and the drain then writes the
// winner to both. An entry with no sidecar, bound first, does not stop a
// later duplicate's sidecar from restoring the facts.
func TestTheNewerSidecarOfDuplicateEntriesWins(t *testing.T) {
	older := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	newer := older.Add(24 * time.Hour)
	oldFacts := assetsidecar.Facts{Rating: stars(1), Tags: []string{"old", "shared"}}
	newFacts := assetsidecar.Facts{Rating: stars(5), Liked: true, Tags: []string{"new", "shared"}}
	cases := []struct {
		name         string
		first, later *time.Time
	}{
		{"older bound first", &older, &newer},
		{"newer bound first", &newer, &older},
		{"no sidecar bound first", nil, &newer},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			f := newFixture(t, 0)
			carry := func(at *time.Time) assetsidecar.Facts {
				if at == &newer {
					return newFacts
				}
				return oldFacts
			}
			f.write(f.primary, "first.jpg", "same bytes")
			if test.first != nil {
				f.writeSidecar(f.primary, "first.jpg", f.content(f.primary, "first.jpg"), carry(test.first), *test.first)
			}
			f.indexAndHash(f.primary)
			f.write(f.primary, "later.jpg", "same bytes")
			f.writeSidecar(f.primary, "later.jpg", f.content(f.primary, "later.jpg"), carry(test.later), *test.later)
			f.indexAndHash(f.primary)

			assetID := f.assetAt(f.primary, "first.jpg")
			if got := f.assetAt(f.primary, "later.jpg"); got != assetID {
				t.Fatalf("the duplicates are bound to %s and %s, want one Asset", assetID, got)
			}
			if got, want := f.facts(assetID), (facts{Rating: ratingOf(5), Liked: true, Tags: "new,shared"}); !sameFacts(got, want) {
				t.Fatalf("facts = %+v, want the newer sidecar's %s", got, want)
			}
			if got, _ := f.outboxTime(assetID); !got.Equal(newer) {
				t.Fatalf("outbox facts time = %s, want the newer sidecar's %s", got, newer)
			}
			f.drain()
			for _, relative := range []string{"first.jpg", "later.jpg"} {
				written := f.sidecar(f.primary, relative)
				if written.Rating == nil || *written.Rating != 5 || !written.Liked || !slices.Equal(written.Tags, []string{"new", "shared"}) || !written.UpdatedAt.Equal(newer) {
					t.Fatalf("%s's sidecar after the drain = %+v, want the newer facts at %s", relative, written, newer)
				}
			}
		})
	}
}

// A sidecar the scan cannot use never fails it: one this build cannot parse,
// one in a newer format, a directory where the file belongs, and one the
// process may not read. Each file is still bound, with no facts.
func TestASidecarThatCannotBeReadDoesNotFailTheScan(t *testing.T) {
	f := newFixture(t, 0)
	place := func(relative string, make func(path string) error) {
		t.Helper()
		f.write(f.primary, relative, "photo "+relative)
		path := f.sidecarPath(f.primary, relative)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := make(path); err != nil {
			t.Fatal(err)
		}
	}
	place("garbage.jpg", func(path string) error { return os.WriteFile(path, []byte("{not json"), 0o644) })
	place("future.jpg", func(path string) error {
		return os.WriteFile(path, []byte(`{"format": 2, "rating": 5}`), 0o644)
	})
	place("directory.jpg", func(path string) error { return os.Mkdir(path, 0o755) })
	unreadable := os.Geteuid() != 0
	if unreadable {
		place("unreadable.jpg", func(path string) error {
			if err := os.WriteFile(path, []byte(`{"format": 1}`), 0o644); err != nil {
				return err
			}
			return os.Chmod(path, 0)
		})
		t.Cleanup(func() { _ = os.Chmod(f.sidecarPath(f.primary, "unreadable.jpg"), 0o644) })
	}

	f.scan(f.primary)
	bound := f.hash(f.primary)

	want := []string{"garbage.jpg", "future.jpg", "directory.jpg"}
	if unreadable {
		want = append(want, "unreadable.jpg")
	}
	if bound != len(want) {
		t.Fatalf("hashing bound %d files, want %d", bound, len(want))
	}
	for _, relative := range want {
		if got := f.facts(f.assetAt(f.primary, relative)); !sameFacts(got, facts{Rating: ratingOf(0)}) {
			t.Fatalf("%s has facts %s from a sidecar that could not be read", relative, got)
		}
	}
}

// An upload into a path that still carries the sidecar of the same bytes (a
// catalog lost, then the same file uploaded again under its name) restores
// the facts like a scan.
func TestBindingKnownContentRestoresItsProvenSidecar(t *testing.T) {
	f := newFixture(t, 0)
	f.write(f.primary, "upload.jpg", "uploaded bytes")
	f.writeSidecar(f.primary, "upload.jpg", f.content(f.primary, "upload.jpg"), assetsidecar.Facts{Liked: true, Tags: []string{"kept"}}, time.Now())

	binding := f.bindKnown(f.primary, "upload.jpg")

	if got := f.facts(binding.AssetID); !sameFacts(got, facts{Liked: true, Tags: "kept"}) {
		t.Fatalf("facts after the upload's binding = %s, want liked and the tag", got)
	}
}

func sameFacts(got, want facts) bool {
	if (got.Rating == nil) != (want.Rating == nil) || (got.Rating != nil && *got.Rating != *want.Rating) {
		return false
	}
	return got.Liked == want.Liked && got.Tags == want.Tags
}
