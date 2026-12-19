package ops_test

import (
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/trash"
	"lumilio.dev/server/internal/trash/ops"
)

func (r *rig) trashAll(user trash.Caller, assets ...id.ID) {
	r.t.Helper()
	if _, err := r.svc.Delete(r.dl(), user, assets, ""); err != nil {
		r.t.Fatal(err)
	}
}

func meta() ops.Meta {
	return ops.Meta{Actor: "web:user:1", User: 1, Confirmation: trash.ConfirmationExplicit}
}

func TestDeletePermanentlyUnlinksTheFileAndPurgesTheAsset(t *testing.T) {
	r := newRig(t)
	a, b := r.photo(r.alice, "d/a.jpg"), r.photo(r.alice, "d/b.jpg")
	r.trashAll(r.admin(), a.Asset)
	// b is active: only a selection of trashed Assets is deleted permanently.
	sel, err := r.svc.Authorize(r.dl(), r.admin(), []id.ID{b.Asset})
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.svc.DeletePermanently(r.dl(), sel, meta())
	rejection(t, err, trash.ReasonNotTrashed)
	sel, _ = r.svc.Authorize(r.dl(), r.admin(), []id.ID{a.Asset})
	got, err := r.svc.DeletePermanently(r.dl(), sel, meta())
	if err != nil {
		t.Fatal(err)
	}
	if got.Files != 1 || got.Entries != 1 || got.Assets != 1 || got.Bytes != 1000 {
		t.Fatalf("result %+v", got)
	}
	if len(r.trashFiles()) != 0 || r.infoRecords() != 0 || r.assetExists(a.Asset) || !r.assetExists(b.Asset) {
		t.Fatal("what was purged")
	}
	if n := r.cat.countConfirmed("delete_permanently", trash.ConfirmationExplicit); n != 1 {
		t.Fatalf("audit rows: %d", n)
	}
}

// A crash between the unlink and the transaction leaves a trashed entry whose
// file is gone: the next purge counts the absent file as unlinked.
func TestAPurgeOfAnEntryWhoseFileIsAlreadyGoneStillPurges(t *testing.T) {
	r := newRig(t)
	a := r.photo(r.alice, "d/a.jpg")
	r.trashAll(r.admin(), a.Asset)
	listed, err := r.cat.TrashedOf(nil, r.dl(), owner.Of(r.alice), []id.ID{a.Asset})
	if err != nil || len(listed) != 1 {
		t.Fatalf("listed %v %v", listed, err)
	}
	if err := r.fx.Gen.Trash.Unlink(r.fx.Repo, listed[0].TrashID, "a.jpg"); err != nil {
		t.Fatal(err)
	}
	sel, _ := r.svc.Authorize(r.dl(), r.admin(), []id.ID{a.Asset})
	if _, err := r.svc.DeletePermanently(r.dl(), sel, meta()); err != nil {
		t.Fatal(err)
	}
	if r.assetExists(a.Asset) {
		t.Fatal("the Asset stayed")
	}
}

// Empty trash covers the caller's scope only and preserves what is outside it.
func TestEmptyTrashRemovesOnlyTheScopesEntries(t *testing.T) {
	r := newRig(t)
	a, b := r.photo(r.alice, "d/a.jpg"), r.photo(r.bob, "d/b.jpg")
	r.trashAll(r.admin(), a.Asset, b.Asset)
	got, err := r.svc.EmptyTrash(r.dl(), owner.Of(r.bob), id.ID{}, meta())
	if err != nil {
		t.Fatal(err)
	}
	if got.Entries != 1 || got.Assets != 1 || r.assetExists(b.Asset) || !r.assetExists(a.Asset) {
		t.Fatalf("result %+v", got)
	}
	if e := r.entry(a.Entry); e.state != asset.EntryTrashed {
		t.Fatalf("alice's entry %+v", e)
	}
	got, err = r.svc.EmptyTrash(r.dl(), owner.Everyone(), r.repo, meta())
	if err != nil || got.Entries != 1 {
		t.Fatalf("everyone: %+v %v", got, err)
	}
	if got, err = r.svc.EmptyTrash(r.dl(), owner.Everyone(), id.ID{}, meta()); err != nil || got.Entries != 0 {
		t.Fatalf("an empty trash: %+v %v", got, err)
	}
}

func TestRemoveMissingTouchesNoFile(t *testing.T) {
	r := newRig(t)
	a, b := r.photo(r.alice, "d/a.jpg"), r.photo(r.alice, "d/b.jpg")
	for _, e := range []id.ID{a.Entry, b.Entry} {
		r.setMissing(e)
	}
	sel, _ := r.svc.Authorize(r.dl(), r.admin(), []id.ID{a.Asset})
	got, err := r.svc.RemoveMissing(r.dl(), sel, id.ID{}, owner.Everyone(), meta())
	if err != nil || got.Entries != 1 || got.Files != 0 || r.assetExists(a.Asset) || !r.assetExists(b.Asset) {
		t.Fatalf("by selection: %+v %v", got, err)
	}
	got, err = r.svc.RemoveMissing(r.dl(), ops.Selected{}, r.repo, owner.Everyone(), meta())
	if err != nil || got.Entries != 1 || r.assetExists(b.Asset) {
		t.Fatalf("by repository: %+v %v", got, err)
	}
	if !r.exists("d/a.jpg") || !r.exists("d/b.jpg") {
		t.Fatal("a file was touched")
	}
}

// INV-29: an unheld file is purged only after the retention, a held one never
// by expiry; accepting retention counts the window from the acceptance.
func TestExpiryHonoursTheRetentionAndTheHolds(t *testing.T) {
	r := newRig(t)
	a, b, c := r.photo(r.alice, "d/a.jpg"), r.photo(r.alice, "d/b.jpg"), r.photo(r.alice, "d/c.jpg")
	r.trashAll(r.admin(), a.Asset, b.Asset, c.Asset)
	r.hold(b.Entry)
	// 29 days: nothing is due.
	r.clk.Advance(29 * 24 * time.Hour)
	if got := r.svc.Pass(r.dl()); got.Expire != nil || got.Expired.Entries != 0 {
		t.Fatalf("early pass: %+v", got)
	}
	// 31 days: a and c are due, the held b is not.
	r.clk.Advance(2 * 24 * time.Hour)
	got := r.svc.Pass(r.dl())
	if got.Expire != nil || got.Expired.Entries != 2 || got.Expired.Files != 2 {
		t.Fatalf("late pass: %+v", got)
	}
	if r.assetExists(a.Asset) || r.assetExists(c.Asset) || !r.assetExists(b.Asset) {
		t.Fatal("what expired")
	}
	if n := r.cat.countActor("trash_expired", "server"); n != 1 {
		t.Fatalf("audit rows: %d", n)
	}
	// The acceptance counts from the instant of the acceptance.
	sel, _ := r.svc.Authorize(r.dl(), r.admin(), []id.ID{b.Asset})
	n, err := r.svc.AcceptRetention(r.dl(), sel, id.ID{}, owner.Everyone(), meta())
	if err != nil || n != 1 {
		t.Fatalf("accept: %d %v", n, err)
	}
	r.clk.Advance(29 * 24 * time.Hour)
	if got := r.svc.Pass(r.dl()); got.Expired.Entries != 0 || !r.assetExists(b.Asset) {
		t.Fatalf("accepted entry expired early: %+v", got)
	}
	r.clk.Advance(2 * 24 * time.Hour)
	if got := r.svc.Pass(r.dl()); got.Expired.Entries != 1 || r.assetExists(b.Asset) {
		t.Fatalf("accepted entry did not expire: %+v", got)
	}
}

func TestExpiryWithNoRetentionFailsAndPurgesNothing(t *testing.T) {
	r := newRig(t)
	svc := ops.New(ops.Config{Catalog: r.cat, Trash: r.fx.Gen.Trash, Scan: r.fx.Scan, Reads: r.fx.Reads, Clock: r.clk})
	a := r.photo(r.alice, "d/a.jpg")
	r.trashAll(r.admin(), a.Asset)
	r.clk.Advance(400 * 24 * time.Hour)
	if _, err := svc.Expire(r.dl()); err == nil {
		t.Fatal("expiry with no retention must fail (INV-29: no default)")
	}
	if !r.assetExists(a.Asset) {
		t.Fatal("purged without a retention")
	}
}

// An entry another action holds is left for the next pass.
func TestExpirySkipsAnEntryAnotherActionHolds(t *testing.T) {
	r := newRig(t)
	a := r.photo(r.alice, "d/a.jpg")
	r.trashAll(r.admin(), a.Asset)
	listed, _ := r.cat.TrashedOf(nil, r.dl(), owner.Of(r.alice), []id.ID{a.Asset})
	release, err := r.svc.Claims().Claim(trash.EntryKey(listed[0].Candidate.Entry))
	if err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(31 * 24 * time.Hour)
	if got, err := r.svc.Expire(r.dl()); err != nil || got.Entries != 0 {
		t.Fatalf("held: %+v %v", got, err)
	}
	release()
	if got, err := r.svc.Expire(r.dl()); err != nil || got.Entries != 1 {
		t.Fatalf("released: %+v %v", got, err)
	}
}
