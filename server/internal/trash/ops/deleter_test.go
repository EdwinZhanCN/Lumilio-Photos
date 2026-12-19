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

// INV-36: the Delete of a merge is the one Delete of the route: one journal with
// the request's id and actor, and a refusal as a whole *trash.Rejection.
func TestTheMergesDeleteIsTheRoutesDelete(t *testing.T) {
	r := newRig(t)
	a, b := r.photo(r.alice, "d/a.jpg"), r.photo(r.alice, "d/b.jpg")
	var d duplicateops.Deleter = r.svc.Deleter()
	err := d.Delete(r.dl(), duplicateops.DeleteRequest{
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
	// Anything that blocks a move refuses the whole request.
	c := r.photo(r.alice, "d/c.jpg")
	r.cat.setReachability(storage.ReachOffline)
	err = d.Delete(r.dl(), duplicateops.DeleteRequest{Scope: owner.Of(r.alice), Assets: []id.ID{c.Asset}})
	rejection(t, err, trash.ReasonRepositoryOffline)
}
