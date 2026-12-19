package ops_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/setup"
	"lumilio.dev/server/internal/setup/ops"
	"lumilio.dev/server/internal/storage"
	storageops "lumilio.dev/server/internal/storage/ops"
)

// commitBarrier commits a path change of rid on the world's coordinator: from
// then on a Repo of rid whose Cutover was stamped before it, the zero Cutover
// included, is refused on an ordinary handle (DESIGN 11, amendment 530).
func (w *world) commitBarrier(rid id.ID) {
	w.t.Helper()
	b := w.coord.Enter(rid)
	defer b.Leave()
	if err := b.Drain(w.dl()); err != nil {
		w.t.Fatal(err)
	}
	if err := b.Commit(); err != nil {
		w.t.Fatal(err)
	}
}

// wantStaleOnAHandle checks the premise of the tests below: the zero Cutover
// setup leaves on its Repo is refused busy by an admitted (not barrier-bound)
// call on rid.
func (w *world) wantStaleOnAHandle(rid id.ID) {
	w.t.Helper()
	repo := repofs.Repo{ID: rid, Location: w.loc, Dir: w.primaryDir()}
	if _, _, err := w.fs.Lifecycle.ListReceipts(repo); !errors.Is(err, repofs.ErrBusy) {
		w.t.Fatalf("an admitted call with the zero Cutover after a commit = %v, want ErrBusy", err)
	}
}

// Every Repo setup builds is used only through a barrier-bound LifecycleFS,
// which does no cutover check (6.6, amendment 530): after a barrier committed
// on the Repository, the review's preview, the adoption, its receipt and the
// replay's receipt still work with the zero Cutover.
func TestAdoptionIsBarrierBoundAfterACommittedCutover(t *testing.T) {
	w := newWorld(t)
	w.admin()
	rid := id.Nth(9001)
	w.looseTree(rid, "Leftover")
	w.write(".lumilio/trash/files/a.jpg", "trashed")
	w.commitBarrier(rid)
	w.wantStaleOnAHandle(rid)

	tg, err := w.svc.PrimaryTarget(nil, w.dl())
	if err != nil {
		t.Fatal(err)
	}
	rv := tg.Review
	if rv == nil || rv.State != setup.PrimaryAdoptable {
		t.Fatalf("review = %+v", rv)
	}
	if rv.Recovery == nil || rv.Recovery.Receipt.Trash.Files != 1 {
		t.Fatalf("recovery preview after a commit = %+v", rv.Recovery)
	}

	spec := ops.AdoptSpec{ExpectedRepositoryID: rid.String(), Consent: storageops.Consent{Token: rv.Assessed.Token}}
	got, err := w.svc.AdoptPrimary(w.dl(), req("c1"), spec)
	if err != nil {
		t.Fatalf("adoption after a commit: %v", err)
	}
	if got.Repository.ID != rid || got.ReceiptID == "" || got.Receipt == nil || got.Receipt.Trash.Files != 1 {
		t.Fatalf("adopted = %+v receipt %q %+v", got.Repository, got.ReceiptID, got.Receipt)
	}

	w.commitBarrier(rid)
	w.wantStaleOnAHandle(rid)
	again, err := w.svc.AdoptPrimary(w.dl(), req("c1"), spec)
	if err != nil {
		t.Fatalf("replay after a commit: %v", err)
	}
	if !again.Replayed || again.ReceiptID != got.ReceiptID || again.Receipt == nil || again.Receipt.ReceiptID != got.ReceiptID {
		t.Fatalf("replay = replayed %v receipt %q %+v", again.Replayed, again.ReceiptID, again.Receipt)
	}
}

// The recovery of an adoption row rolls its files back through the same
// barrier-bound LifecycleFS, so a committed cutover on the Repository does not
// refuse it.
func TestAdoptionRecoveryIsBarrierBoundAfterACommittedCutover(t *testing.T) {
	w := newWorld(t)
	w.admin()
	rid := id.Nth(9001)
	w.looseTree(rid, "Leftover")
	w.write(".lumilio/trash/files/a.jpg", "trashed")
	receipt := w.crashedAdoption(rid, "crash")
	w.restart()
	w.commitBarrier(rid)
	w.wantStaleOnAHandle(rid)

	w.recoverAdoptions()
	if row := w.journal("crash"); row == nil || row.Status != storage.StatusRolledBack {
		t.Fatalf("journal = %+v", row)
	}
	if w.receiptExists(receipt) || !w.exists(".lumilio/trash/files/a.jpg") {
		t.Fatal("the rollback after a commit did not restore the tree")
	}
}
