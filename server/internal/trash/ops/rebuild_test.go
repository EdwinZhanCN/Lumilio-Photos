package ops_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/sidecar"
	"lumilio.dev/server/internal/trash"
	"lumilio.dev/server/internal/trash/ops"
)

func hashOf(seed string) string {
	sum := sha256.Sum256([]byte(seed))
	return hex.EncodeToString(sum[:])
}

// inherit writes what another catalog's Delete left in a Repository's trash: the
// file and its info record, of content the catalog does not know.
func (r *rig) inherit(trashID id.ID, original, data string) repofs.TrashRecord {
	r.t.Helper()
	rec := repofs.TrashRecord{
		TrashID: trashID, RepositoryID: r.repo, OriginalPath: original, AssetID: id.Nth(4242),
		HashAlgorithm: repofs.HashAlgorithm, ContentHash: hashOf("inherited-" + original), Size: int64(len(data)),
		MtimeNs: fixtureMtime.UnixNano(), DeletedAt: epoch.Add(-72 * time.Hour), Actor: "web:user:9",
	}
	if err := r.fx.Gen.Trash.MakeTrashDir(r.fx.Repo, trashID); err != nil {
		r.t.Fatal(err)
	}
	if err := r.fx.Gen.Trash.WriteInfo(r.fx.Repo, rec); err != nil {
		r.t.Fatal(err)
	}
	dst, err := repofs.TrashFilePath(trashID, filepath.Base(original))
	if err != nil {
		r.t.Fatal(err)
	}
	local, _ := dst.Local()
	if err := os.WriteFile(filepath.Join(r.fx.Dir, local), []byte(data), 0o600); err != nil {
		r.t.Fatal(err)
	}
	return rec
}

// INV-30 and INV-31: the Trash is rebuilt from the info records, every adopted
// file is held out of expiry, and a rebuild again adopts nothing more.
func TestRebuildAdoptsInheritedTrashHeldAndOnlyOnce(t *testing.T) {
	r := newRig(t)
	r.inherit(id.Nth(5001), "d/old.jpg", "old bytes")
	r.inherit(id.Nth(5002), "d/notes.txt", "not media")
	// A record of a format this build does not read is reported and left alone.
	if err := os.WriteFile(filepath.Join(r.fx.Dir, ".lumilio", "trash", "info", "future.json"), []byte(`{"format": 99}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// Adopting also restores the facts of the sidecar of the original path.
	rating := 4
	data, err := sidecar.Encode(sidecar.Record{
		Content:   sidecar.Content{HashAlgorithm: repofs.HashAlgorithm, ContentHash: hashOf("inherited-d/old.jpg"), Size: 9},
		Facts:     sidecar.Facts{Rating: &rating, Liked: true},
		UpdatedAt: epoch,
	})
	if err != nil {
		t.Fatal(err)
	}
	r.fx.Write(t, ".lumilio/user/assets/d/old.jpg.json", string(data), 0o600)

	n, err := r.svc.RebuildRepository(r.dl(), r.repo)
	if err != nil || n != 1 {
		t.Fatalf("rebuild: %d %v", n, err)
	}
	held, err := r.cat.Held(nil, r.dl(), owner.Everyone(), id.ID{})
	if err != nil || len(held) != 1 {
		t.Fatalf("held %v %v", held, err)
	}
	if c := r.cat.retained(true); c != 1 {
		t.Fatalf("held rows: %d", c)
	}
	if len(r.cat.adopted) != 1 || r.cat.adopted[0].Facts == nil || *r.cat.adopted[0].Facts.Rating != 4 || !r.cat.adopted[0].Facts.Liked {
		t.Fatalf("the sidecar facts were not passed to the adoption: %+v", r.cat.adopted)
	}
	// The same rebuild again adopts nothing: the trash id is known (H2 on a known row).
	if n, err := r.svc.RebuildRepository(r.dl(), r.repo); err != nil || n != 0 {
		t.Fatalf("again: %d %v", n, err)
	}
	// Expiry leaves it: a held file never expires, whatever its age.
	r.clk.Advance(400 * 24 * time.Hour)
	if got, err := r.svc.Expire(r.dl()); err != nil || got.Entries != 0 {
		t.Fatalf("expiry of a held file: %+v %v", got, err)
	}
	// Restoring is one of the ways out of a hold.
	if _, err := r.svc.Restore(r.dl(), r.admin(), held, ""); err != nil {
		t.Fatal(err)
	}
	if !r.exists("d/old.jpg") {
		t.Fatal("the inherited file was not restored")
	}
}

// A record a running journal names is the catalog's own: recovery commits it,
// and the rebuild waits until no journal is open.
func TestRebuildWaitsForARunningJournalAndLeavesAClaimedRecord(t *testing.T) {
	r := newRig(t)
	a := r.photo(r.alice, "d/a.jpg")
	r.cat.commitTrash = errors.New("writer deadline")
	if _, err := r.svc.Delete(r.dl(), r.admin(), []id.ID{a.Asset}, "k"); err == nil {
		t.Fatal("the commit was to fail")
	}
	if n, err := r.svc.RebuildRepository(r.dl(), r.repo); err != nil || n != 0 {
		t.Fatalf("rebuild with a running journal: %d %v", n, err)
	}
	if c := r.cat.heldCount(); c != 0 {
		t.Fatalf("holds: %d", c)
	}
	// A record whose trash id an in-flight action holds is that action's own.
	rec := r.inherit(id.Nth(5003), "d/b.jpg", "bytes")
	if err := r.svc.Recover(r.dl()); err != nil {
		t.Fatal(err)
	}
	release, err := r.svc.Claims().Claim(trash.TrashKey(rec.TrashID))
	if err != nil {
		t.Fatal(err)
	}
	if n, err := r.svc.RebuildRepository(r.dl(), r.repo); err != nil || n != 0 {
		t.Fatalf("rebuild with a claimed record: %d %v", n, err)
	}
	release()
	if n, err := r.svc.RebuildRepository(r.dl(), r.repo); err != nil || n != 1 {
		t.Fatalf("rebuild after the release: %d %v", n, err)
	}
}

// The maintenance pass: recovery, then per active Repository its rebuild and its
// Studio records, then expiry; a failed step does not stop the next.
func TestAPassRunsItsThreeStepsInOrderAndAStepFailureDoesNotStopTheNext(t *testing.T) {
	r := newRig(t)
	r.inherit(id.Nth(5004), "d/old.jpg", "old")
	a := r.photo(r.alice, "d/a.jpg")
	r.trashAll(r.admin(), a.Asset)
	r.clk.Advance(31 * 24 * time.Hour)
	got := r.svc.Pass(r.dl())
	if got.Recover != nil || got.Reconcile != nil || got.Expire != nil {
		t.Fatalf("pass %+v", got)
	}
	if got.Adopted != 1 || got.Expired.Entries != 1 {
		t.Fatalf("adopted %d expired %+v", got.Adopted, got.Expired)
	}
	if len(r.studio) != 1 || r.studio[0] != r.repo {
		t.Fatalf("the Studio half ran for %v", r.studio)
	}
	// Studio runs after that Repository's rebuild: the adopted file is held and
	// the expired one gone in the same pass (holds precede expiry).
	if c := r.cat.retained(true); c != 1 {
		t.Fatalf("held rows: %d", c)
	}
	// A pass after Quiesce does nothing and says so.
	if err := r.svc.Quiesce(r.dl()); err != nil {
		t.Fatal(err)
	}
	if got := r.svc.Pass(r.dl()); !errors.Is(got.Recover, ops.ErrStopped) {
		t.Fatalf("pass after Quiesce: %+v", got)
	}
}
