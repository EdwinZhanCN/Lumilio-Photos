package ops_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/trash"
	"lumilio.dev/server/internal/trash/ops"
)

func (r *rig) reads() *ops.Reads {
	return ops.NewReads(ops.ReadsConfig{Catalog: r.cat})
}

func TestImpactCountsPresentFilesOnceEachAssetAndAuthorizesFirst(t *testing.T) {
	r := newRig(t)
	a, b := r.photo(r.alice, "d/a.jpg"), r.photo(r.alice, "d/b.jpg")
	r.trashAll(r.admin(), b.Asset)
	got, err := r.svc.Impact(r.dl(), r.admin(), []id.ID{a.Asset, a.Asset, b.Asset})
	if err != nil {
		t.Fatal(err)
	}
	if got.Assets != 2 || got.Files != 1 || got.Bytes != 1000 || got.RetentionDays != 30 ||
		len(got.Repositories) != 1 || got.Repositories[0].Name != "Primary" || got.Repositories[0].ID != r.repo {
		t.Fatalf("impact %+v", got)
	}
	_, err = r.svc.Impact(r.dl(), r.bobCaller(), []id.ID{a.Asset})
	var refusal problem.Refusal
	if !errors.As(err, &refusal) || refusal.Code != problem.AuthPermissionDenied {
		t.Fatalf("another user's: %v", err)
	}
	got, err = r.svc.Impact(r.dl(), r.admin(), nil)
	if err != nil || got.Assets != 0 || got.Repositories == nil {
		t.Fatalf("empty: %+v %v", got, err)
	}
}

func TestAvailabilityFollowsTheCopiesAndTheLifecycle(t *testing.T) {
	r := newRig(t)
	a := r.photo(r.alice, "d/a.jpg")
	rd := r.reads()
	if got, err := rd.Availability(nil, r.dl(), r.admin(), a.Asset); err != nil || got != ops.Available {
		t.Fatalf("active: %q %v", got, err)
	}
	r.trashAll(r.admin(), a.Asset)
	if got, err := rd.Availability(nil, r.dl(), r.admin(), a.Asset); err != nil || got != ops.Trashed {
		t.Fatalf("trashed: %q %v", got, err)
	}
	// Every Repository holding a copy is unreachable: offline wins over trashed.
	r.cat.setReachability(storage.ReachOffline)
	if got, err := rd.Availability(nil, r.dl(), r.admin(), a.Asset); err != nil || got != ops.Offline {
		t.Fatalf("offline: %q %v", got, err)
	}
	if _, err := rd.Availability(nil, r.dl(), trash.Caller{}, a.Asset); err == nil {
		t.Fatal("nobody may ask for an Asset that has an owner")
	}
	var refusal problem.Refusal
	if _, err := rd.Availability(nil, r.dl(), r.admin(), id.Nth(999999)); !errors.As(err, &refusal) || refusal.Code != problem.AboutNotFound {
		t.Fatalf("unknown: %v", err)
	}
}

// A Repository that is offline refuses a Delete as a whole, before any move or
// journal: the Rejection `repository_offline` (E5 is the window after it).
func TestDeleteOfAnOfflineRepositoryIsRejectedBeforeAnyMove(t *testing.T) {
	r := newRig(t)
	a := r.photo(r.alice, "d/a.jpg")
	r.cat.setReachability(storage.ReachOffline)
	_, err := r.svc.Delete(r.dl(), r.admin(), []id.ID{a.Asset}, "")
	rej := rejection(t, err, trash.ReasonRepositoryOffline)
	if got := rej.Actions(); len(got) != 1 || got[0] != "reconnect" {
		t.Fatalf("actions %v", got)
	}
	// The row's reachability is decided by the handle's open after the
	// admission (amendment 529), not by the trash before it.
	if !errors.Is(rej.Cause, repofs.ErrOffline) {
		t.Fatalf("an offline row is the open's offline: %v", rej.Cause)
	}
	if !r.exists("d/a.jpg") || len(r.cat.journals) != 0 {
		t.Fatal("something moved")
	}
	r.cat.setReachability(storage.ReachMaintenance)
	_, err = r.svc.Delete(r.dl(), r.admin(), []id.ID{a.Asset}, "")
	rej = rejection(t, err, trash.ReasonRepositoryOffline)
	if !errors.Is(rej.Cause, repofs.ErrBusy) {
		t.Fatalf("a Repository a storage command holds is busy, not offline: %v", rej.Cause)
	}
}

func TestHeldListsTheScopesHeldAssets(t *testing.T) {
	r := newRig(t)
	a, b := r.photo(r.alice, "d/a.jpg"), r.photo(r.bob, "d/b.jpg")
	r.trashAll(r.admin(), a.Asset, b.Asset)
	r.hold(a.Entry)
	r.hold(b.Entry)
	rd := r.reads()
	mine, err := rd.Held(nil, r.dl(), owner.Of(r.bob), id.ID{})
	if err != nil || len(mine) != 1 || mine[0] != b.Asset {
		t.Fatalf("bob's: %v %v", mine, err)
	}
	all, err := rd.Held(nil, r.dl(), owner.Everyone(), r.repo)
	if err != nil || len(all) != 2 {
		t.Fatalf("all: %v %v", all, err)
	}
}
