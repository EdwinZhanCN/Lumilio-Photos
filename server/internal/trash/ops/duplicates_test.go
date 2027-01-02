package ops_test

import (
	"testing"

	"lumilio.dev/server/internal/asset"
	duplicateops "lumilio.dev/server/internal/duplicate/ops"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/trash"
)

// INV-36: the trash of a merge is the one of the routes: one journal with
// the request's id and actor, and a refusal as a whole *trash.Rejection.
func TestTheMergesTrashIsTheRoutesTrash(t *testing.T) {
	r := newRig(t)
	a, b := r.photo(r.alice, "d/a.jpg"), r.photo(r.alice, "d/b.jpg")
	var d duplicateops.Trash = r.svc.Duplicates()
	err := d.Delete(r.dl(), duplicateops.TrashRequest{
		Scope: owner.Of(r.alice), Assets: []id.ID{a.Asset, b.Asset}, RequestID: "merge-1", Actor: "web:user:1", User: r.alice,
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := r.cat.journalsWhere(func(j trash.OperationRow) bool {
		return j.RequestID == "merge-1" && j.Actor == "web:user:1" && j.Status == trash.StatusCompleted
	}); n != 1 {
		t.Fatalf("journals: %d", n)
	}
	if e := r.entry(a.Entry); e.state != asset.EntryTrashed {
		t.Fatalf("entry %+v", e)
	}
	// Its undo is the route's Restore.
	if err := d.Restore(r.dl(), duplicateops.TrashRequest{Scope: owner.Of(r.alice), Assets: []id.ID{a.Asset, b.Asset}, Actor: "web:user:1", User: r.alice}); err != nil {
		t.Fatal(err)
	}
	if e := r.entry(a.Entry); e.state != asset.EntryPresent || !r.exists("d/a.jpg") {
		t.Fatalf("restored entry %+v", e)
	}
	// Anything that blocks a move refuses the whole request.
	c := r.photo(r.alice, "d/c.jpg")
	r.cat.setReachability(storage.ReachOffline)
	err = d.Delete(r.dl(), duplicateops.TrashRequest{Scope: owner.Of(r.alice), Assets: []id.ID{c.Asset}})
	rejection(t, err, trash.ReasonRepositoryOffline)
}
