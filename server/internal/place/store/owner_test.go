package store_test

import (
	"testing"

	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/place"
	"lumilio.dev/server/internal/place/store"
)

// TestOwnerScope reads and writes as the other owner and as the invalid scope
// (INV-07): every function of the store finds nothing of alice's and changes
// nothing. Everyone and System are the administrator's and the pipeline's
// scopes and see every owner, as the old nil owner did.
func TestOwnerScope(t *testing.T) {
	w := newWorld(t)
	w.enable()
	w.photo(w.alice, "a.jpg", tokyoLat, tokyoLon)
	w.photo(w.bob, "b.jpg", louvreLat, louvreLon)
	w.project(w.alice)
	w.project(w.bob)
	w.exec(`UPDATE location_clusters SET geocode_status = 'resolved', city = 'Tokyo', country = 'Japan' WHERE owner_id = ?1`, int64(w.alice))
	// A prepared turn for alice's scope and a dirty scope to act on.
	w.photo(w.alice, "a2.jpg", eiffelLat, eiffelLon)
	row := view(w, projection.Row(sys, w.repo[w.alice], w.alice))
	prep := view(w, projection.Prepare(sys, w.repo[w.alice], w.alice, row.Source, w.newID))
	var aliceCluster string
	for _, c := range view(w, clusters.List(owner.Of(w.alice), store.ListQuery{Limit: 10})).Clusters {
		aliceCluster = c.ID
	}
	aliceItem := clusterID(w, aliceCluster)
	aliceItem.Event, aliceItem.Label = place.ClusterOnCacheHit, str("stolen")
	rrow := view(w, resolution.Row())
	before := w.snapshot()

	for _, sc := range []owner.Scope{owner.Of(w.bob), {}} {
		if page := view(w, clusters.List(sc, store.ListQuery{Limit: 10, Repository: w.repo[w.alice].String()})); page.Total != 0 || len(page.Clusters) != 0 {
			t.Errorf("scope %v lists alice's clusters: %+v", sc, page)
		}
		if page := view(w, clusters.Places(sc, store.PlacesQuery{Limit: 10, Repository: w.repo[w.alice].String()})); page.Total != 0 || len(page.Places) != 0 {
			t.Errorf("scope %v lists alice's places: %+v", sc, page)
		}
		if s := view(w, clusters.Snapshot(sc, w.repo[w.alice], w.alice)); len(s.Desired)+len(s.Stored) != 0 {
			t.Errorf("scope %v plans alice's scope: %+v", sc, s)
		}
		if p := view(w, clusters.Pending(sc, w.now, 10)); sc == (owner.Scope{}) && len(p) != 0 {
			t.Errorf("the invalid scope lists pending clusters: %+v", p)
		}
		if s := view(w, clusters.Schedule(sc)); sc == (owner.Scope{}) && s.Pending != 0 {
			t.Errorf("the invalid scope has a schedule: %+v", s)
		}
		if got := view(w, projection.Row(sc, w.repo[w.alice], w.alice)); got != nil {
			t.Errorf("scope %v reads alice's row: %+v", sc, got)
		}
		if st := view(w, projection.State(sc, w.repo[w.alice], w.alice)); st != place.ProjectionAbsent {
			t.Errorf("scope %v: state %v", sc, st)
		}
		if p := view(w, projection.Prepare(sc, w.repo[w.alice], w.alice, row.Source, w.newID)); !p.Noop {
			t.Errorf("scope %v prepares alice's scope: %+v", sc, p)
		}
		if res := unchanged(w, "commit", projection.Commit(sc, prep, uint64(row.Source))); res.Outcome != place.CommitStale {
			t.Errorf("scope %v commits alice's turn: %+v", sc, res)
		}
		refuses(w, "fail", projection.Fail(sc, w.repo[w.alice], w.alice, row.Source, "x"), tableRefusal)
		if moved := unchanged(w, "mark-dirty", projection.MarkDirty(sc, w.repo[w.alice], w.alice)); moved {
			t.Errorf("scope %v marked alice's scope dirty", sc)
		}
		if n := unchanged(w, "retry", projection.Retry(sc, 10)); n != 0 {
			t.Errorf("scope %v retried %d scopes", sc, n)
		}
		if plan := view(w, projection.Derive(sc, 10)); sc == (owner.Scope{}) && len(plan.Due) != 0 {
			t.Errorf("the invalid scope derived %+v", plan)
		}
		// A resolution batch of alice's cluster, committed as bob: the item is
		// skipped like a cluster that is gone, and the row advances only by
		// the claim.
		unchanged(w, "resolution item", resolution.Commit(sc, store.PreparedResolution{Revision: int64(rrow.Source), Items: []store.Resolved{aliceItem}}, rrow.Version))
		if after := w.snapshot(); after != before {
			t.Errorf("scope %v changed the catalog:\n%s\n%s", sc, before, after)
		}
	}
	// A rebuild request as bob moves bob's scope only (checked in TestRequestRebuild); the
	// invalid scope moves none.
	if r := must(w, projection.RequestRebuild(owner.Scope{}, "")); r.Scopes != 0 {
		t.Errorf("the invalid scope rebuilt %d scopes", r.Scopes)
	}
	// The owner and the wide scopes see what they should.
	if page := view(w, clusters.List(owner.Of(w.alice), store.ListQuery{Limit: 10})); page.Total != 1 {
		t.Errorf("alice lists %d", page.Total)
	}
	for _, sc := range []owner.Scope{owner.Everyone(), owner.System()} {
		if page := view(w, clusters.List(sc, store.ListQuery{Limit: 10})); page.Total != 2 {
			t.Errorf("scope %v lists %d clusters", sc, page.Total)
		}
	}
	if p := view(w, projection.Derive(owner.Everyone(), 10)); len(p.Due) != 1 {
		t.Errorf("everyone derives %+v", p)
	}
}
