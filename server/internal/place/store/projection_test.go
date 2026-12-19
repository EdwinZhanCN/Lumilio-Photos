package store_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/place"
	"lumilio.dev/server/internal/place/store"
	"lumilio.dev/server/internal/work/states"
)

// The coordinates of the recordings (judge/fixtures): their geohashes.
const (
	tokyoLat, tokyoLon   = 35.6586, 139.7454 // xn76ggr
	eiffelLat, eiffelLon = 48.8584, 2.2945   // u09tunq
	louvreLat, louvreLon = 48.8606, 2.3376   // u09tvny
)

func (w *world) geohashes(user owner.UserID) []string {
	w.t.Helper()
	var out []string
	for _, c := range view(w, clusters.List(owner.Of(user), store.ListQuery{Limit: 100})).Clusters {
		out = append(out, c.Geohash)
	}
	return out
}

// source-advance (the followers of this schema): every cell, through the
// source store: Absent -> dirty, dirty -> dirty, clean -> dirty,
// terminal-failed -> dirty with the error cleared.
func TestSourceAdvanceFollowers(t *testing.T) {
	w := newWorld(t)
	repo, user := w.repo[w.alice], w.alice
	if w.state(user) != place.ProjectionAbsent {
		t.Fatal("a scope with no entry has a row")
	}
	in := w.photo(user, "a.jpg", tokyoLat, tokyoLon)
	row := view(w, projection.Row(sys, repo, user))
	if row == nil || place.ProjectionOf(row) != place.ProjectionDirty || row.Published != 0 {
		t.Fatalf("Absent x source-advance: %+v", row)
	}
	first := row.Source
	// dirty -> dirty: a fact the projection reads changes.
	w.meta(in, louvreLat, louvreLon, time.Time{})
	if row = view(w, projection.Row(sys, repo, user)); row.Source <= first || place.ProjectionOf(row) != place.ProjectionDirty {
		t.Fatalf("dirty x source-advance: %+v", row)
	}
	// clean -> dirty.
	w.project(user)
	if w.state(user) != place.ProjectionClean {
		t.Fatal("the projection did not publish")
	}
	w.meta(in, eiffelLat, eiffelLon, time.Time{})
	if w.state(user) != place.ProjectionDirty {
		t.Fatal("clean x source-advance did not leave clean")
	}
	// terminal-failed -> dirty, the error cleared by the follower.
	must(w, projection.Fail(sys, repo, user, view(w, projection.Row(sys, repo, user)).Source, "boom"))
	if w.state(user) != place.ProjectionTerminalFailed {
		t.Fatal("terminal-failure did not record")
	}
	w.meta(in, louvreLat, louvreLon, time.Time{})
	if row = view(w, projection.Row(sys, repo, user)); place.ProjectionOf(row) != place.ProjectionDirty || row.TerminalError != "" {
		t.Fatalf("terminal-failed x source-advance: %+v", row)
	}
	// A fact that is not read changes nothing: the same position again, a
	// capture time of the file.
	before := w.snapshot()
	w.meta(in, louvreLat, louvreLon, time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC))
	if w.snapshot() != before {
		t.Error("an unread fact advanced the source revision")
	}
}

// The other sources: a file entry that stops being present and a purge. The
// scope-delete cells (a user's or a Repository's removal) are references of
// the schema (rule fk-action); no function a store test may call removes
// either row (storage/compose.RemoveRepository is built later).
func TestSourceAdvanceOfEntriesAndScopeDelete(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, "a.jpg", tokyoLat, tokyoLon)
	w.project(w.alice)
	rev := view(w, projection.Row(sys, w.repo[w.alice], w.alice)).Source
	w.trash(a)
	if row := view(w, projection.Row(sys, w.repo[w.alice], w.alice)); row.Source <= rev || place.ProjectionOf(row) != place.ProjectionDirty {
		t.Fatalf("a trashed entry did not advance the source: %+v", row)
	}
	w.project(w.alice)
	if len(w.geohashes(w.alice)) != 0 {
		t.Errorf("clusters after the only photo was trashed: %v", w.geohashes(w.alice))
	}
	w.purge(w.photo(w.alice, "b.jpg", eiffelLat, eiffelLon))
	if w.state(w.alice) != place.ProjectionDirty {
		t.Error("a purge did not advance the source")
	}
}

// A projection turn creates the clusters of the located photos of a scope,
// and nothing else: no photo without a position, no other owner, no trashed
// photo.
func TestProjectionBuildsClusters(t *testing.T) {
	w := newWorld(t)
	w.photo(w.alice, "tokyo.jpg", tokyoLat, tokyoLon)
	w.photo(w.alice, "louvre.jpg", louvreLat, louvreLon)
	w.photo(w.alice, "eiffel.jpg", eiffelLat, eiffelLon)
	w.plain(w.alice, "nowhere.jpg")
	w.photo(w.bob, "bob.jpg", louvreLat, louvreLon)
	if turns := w.project(w.alice); turns != 1 {
		t.Errorf("turns = %d", turns)
	}
	got := w.geohashes(w.alice)
	if fmt.Sprint(got) == "" || len(got) != 3 {
		t.Fatalf("alice's clusters: %v", got)
	}
	if n := w.count(`SELECT count(*) FROM location_clusters WHERE owner_id = ?1`, int64(w.bob)); n != 0 {
		t.Error("alice's projection made bob's cluster")
	}
	for _, c := range view(w, clusters.List(owner.Of(w.alice), store.ListQuery{Limit: 10})).Clusters {
		if c.Status != place.ClusterDisabled || c.Provider == nil || *c.Provider != "disabled" || c.PhotoCount != 1 || c.Precision != 7 ||
			c.Label != nil || c.GeocodedAt != nil {
			t.Errorf("cluster %+v", c)
		}
	}
	if n := w.count(`SELECT count(*) FROM location_cluster_assets`); n != 3 {
		t.Errorf("members = %d", n)
	}
	if w.state(w.alice) != place.ProjectionClean {
		t.Error("the scope is not published")
	}
	if n := w.count(`SELECT count(*) FROM location_resolution_pipeline_state`); n != 0 {
		t.Error("geocoding is disabled and a resolution was requested")
	}
	// The same projection again is nothing to do.
	row := view(w, projection.Row(sys, w.repo[w.alice], w.alice))
	p := view(w, projection.Prepare(sys, w.repo[w.alice], w.alice, row.Source, w.newID))
	if !p.Noop {
		t.Errorf("a published scope prepares %+v", p)
	}
	w.project(w.bob)
	if len(w.geohashes(w.bob)) != 1 {
		t.Error("bob has no cluster")
	}
}

// Two photos of one geohash make one cluster at their mean; changing one
// moves the centroid (topology-update) and returns a resolved cluster to
// pending when geocoding is enabled.
func TestTopologyUpdateClearsTheNames(t *testing.T) {
	w := newWorld(t)
	w.enable()
	a := w.photo(w.alice, "a.jpg", louvreLat, louvreLon)
	w.photo(w.alice, "b.jpg", louvreLat+0.0001, louvreLon+0.0001)
	w.project(w.alice)
	c := view(w, clusters.List(owner.Of(w.alice), store.ListQuery{Limit: 100})).Clusters
	if len(c) != 1 || c[0].PhotoCount != 2 || c[0].Status != place.ClusterPending || c[0].Provider != nil {
		t.Fatalf("clusters %+v", c)
	}
	// Resolve it, then move a photo inside the geohash.
	w.exec(`UPDATE location_clusters SET label = 'Paris', city = 'Paris', geocode_status = 'resolved', provider = 'nominatim', geocoded_at = 5, geocode_attempt_count = 2`)
	w.meta(a, louvreLat+0.0002, louvreLon, time.Time{})
	w.project(w.alice)
	c = view(w, clusters.List(owner.Of(w.alice), store.ListQuery{Limit: 100})).Clusters
	if len(c) != 1 || c[0].Status != place.ClusterPending || c[0].Label != nil || c[0].City != nil || c[0].GeocodedAt != nil || c[0].Provider != nil {
		t.Fatalf("a topology update kept the names: %+v", c)
	}
	if n := w.count(`SELECT geocode_attempt_count FROM location_clusters`); n != 0 {
		t.Errorf("attempts = %d", n)
	}
	// With geocoding disabled the cluster is disabled again (the old statement).
	w.exec(`UPDATE place_geocoding SET provider = 'disabled'`)
	w.meta(a, louvreLat+0.0003, louvreLon, time.Time{})
	w.project(w.alice)
	c = view(w, clusters.List(owner.Of(w.alice), store.ListQuery{Limit: 100})).Clusters
	if c[0].Status != place.ClusterDisabled || c[0].Provider == nil || *c[0].Provider != "disabled" {
		t.Fatalf("disabled topology update: %+v", c[0])
	}
}

// A scope with more than eight mutations takes several turns; every turn but
// the last leaves the scope dirty and the revision unpublished.
func TestProjectionTurnsAreBounded(t *testing.T) {
	w := newWorld(t)
	n := 0
	for g := 0; g < 5; g++ {
		for i := 0; i < 17; i++ {
			n++
			w.photo(w.alice, fmt.Sprintf("p%03d.jpg", n), 10+float64(g)*10, 20+float64(i)*0.000001)
		}
	}
	row := view(w, projection.Row(sys, w.repo[w.alice], w.alice))
	p := view(w, projection.Prepare(sys, w.repo[w.alice], w.alice, row.Source, w.newID))
	if p.Turn.Complete || len(p.Turn.Mutations) != place.MaxWriteTransactionsPerTurn {
		t.Fatalf("first turn: complete %v, %d mutations", p.Turn.Complete, len(p.Turn.Mutations))
	}
	res := must(w, projection.Commit(sys, p, uint64(row.Source)))
	if res.Outcome != place.CommitApplied || res.Event != string(place.ProjectionOnApplyPartial) {
		t.Fatalf("partial commit: %+v", res)
	}
	if w.state(w.alice) != place.ProjectionDirty {
		t.Fatal("a partial turn published")
	}
	if turns := w.project(w.alice); turns != 1 {
		t.Errorf("second turn count %d", turns)
	}
	if w.state(w.alice) != place.ProjectionClean || w.count(`SELECT sum(photo_count) FROM location_clusters`) != 85 || w.count(`SELECT count(*) FROM location_cluster_assets`) != 85 {
		t.Error("the scope did not converge")
	}
}

// commit-stale and commit-duplicate: a turn planned at an older revision, a
// scope that is gone, and the same complete turn twice change nothing.
func TestProjectionCommitRefusals(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, "a.jpg", tokyoLat, tokyoLon)
	repo := w.repo[w.alice]
	row := view(w, projection.Row(sys, repo, w.alice))
	p := view(w, projection.Prepare(sys, repo, w.alice, row.Source, w.newID))

	// The source moves on after the turn was planned: commit-stale, nothing written.
	w.meta(a, eiffelLat, eiffelLon, time.Time{})
	res := unchanged(w, "stale", projection.Commit(sys, p, uint64(row.Source)))
	if res.Outcome != place.CommitStale || res.Event != string(place.ProjectionOnCommitStale) {
		t.Errorf("stale: %+v", res)
	}
	// Preparing for the old revision is stale too.
	if _, err := look(w, projection.Prepare(sys, repo, w.alice, row.Source, w.newID)); !errors.Is(err, place.ErrStale) {
		t.Errorf("prepare at an old revision: %v", err)
	}
	// A scope with no row: apply is refused (OutcomeStale).
	gone := store.Prepared{Repository: w.repo[w.bob], Owner: w.bob, Source: 1, Turn: place.Turn{Complete: true}}
	if res = unchanged(w, "absent", projection.Commit(sys, gone, 1)); res.Outcome != place.CommitStale {
		t.Errorf("absent: %+v", res)
	}
	// A prepared noop of a missing scope.
	if np := view(w, projection.Prepare(sys, w.repo[w.bob], w.bob, 3, w.newID)); !np.Noop || !np.Turn.Complete || np.Source != 3 {
		t.Errorf("absent prepare: %+v", np)
	}
	// Invalid fences are refused before any read.
	for name, f := range map[string]func() error{
		"no repository": func() error {
			_, e := look(w, projection.Prepare(sys, id.ID{}, w.alice, 1, w.newID))
			return e
		},
		"no owner": func() error {
			_, e := look(w, projection.Prepare(sys, repo, 0, 1, w.newID))
			return e
		},
		"no revision": func() error {
			_, e := look(w, projection.Prepare(sys, repo, w.alice, 0, w.newID))
			return e
		},
	} {
		if err := f(); !errors.Is(err, place.ErrIncomplete) {
			t.Errorf("%s: %v", name, err)
		}
	}
	refuses(w, "commit without a version", projection.Commit(sys, p, 0), is(place.ErrIncomplete))

	// commit-duplicate: the same complete turn after it was applied.
	row = view(w, projection.Row(sys, repo, w.alice))
	p = view(w, projection.Prepare(sys, repo, w.alice, row.Source, w.newID))
	if res = must(w, projection.Commit(sys, p, uint64(row.Source))); res.Outcome != place.CommitApplied || res.Event != string(place.ProjectionOnApplyComplete) {
		t.Fatalf("apply-complete: %+v", res)
	}
	if res = unchanged(w, "duplicate", projection.Commit(sys, p, uint64(row.Source))); res.Outcome != place.CommitDuplicate {
		t.Errorf("duplicate: %+v", res)
	}
	// A partial turn on a published row is ignored (clean x apply-partial).
	p.Turn.Complete = false
	if res = unchanged(w, "clean partial", projection.Commit(sys, p, uint64(row.Source))); res.Outcome != place.CommitStale || res.Event != string(place.ProjectionOnApplyPartial) {
		t.Errorf("clean partial: %+v", res)
	}
}

// A turn whose clusters are not what the catalog holds is rolled back whole
// with place.ErrStale: a geohash that already has a cluster, a cluster that
// is no longer there.
func TestProjectionCommitConflictRollsBack(t *testing.T) {
	w := newWorld(t)
	w.photo(w.alice, "a.jpg", tokyoLat, tokyoLon)
	repo := w.repo[w.alice]
	row := view(w, projection.Row(sys, repo, w.alice))
	p := view(w, projection.Prepare(sys, repo, w.alice, row.Source, w.newID))
	// A cluster of that geohash appears between prepare and commit.
	w.exec(`INSERT INTO location_clusters (cluster_id, owner_id, repository_id, geohash, centroid_latitude, centroid_longitude, photo_count, geocode_status, created_at, updated_at)
		VALUES (?1, ?2, ?3, 'xn76ggr', 1, 1, 0, 'disabled', 1, 1)`, w.newID().String(), int64(w.alice), repo.String())
	refuses(w, "create over an existing geohash", projection.Commit(sys, p, uint64(row.Source)), is(place.ErrStale))

	// A topology update of a cluster that vanished.
	p2 := store.Prepared{Repository: repo, Owner: w.alice, Source: row.Source, Turn: place.Turn{Complete: true, Mutations: []place.Mutation{
		{Cluster: w.newID(), Geohash: "zzz", UpdateTopology: true},
	}}}
	refuses(w, "update of a missing cluster", projection.Commit(sys, p2, uint64(row.Source)), is(place.ErrStale))
	p3 := store.Prepared{Repository: repo, Owner: w.alice, Source: row.Source, Turn: place.Turn{Complete: true, Mutations: []place.Mutation{
		{Cluster: w.newID(), Geohash: "zzz", DeleteIfEmpty: true},
	}}}
	refuses(w, "delete of a missing cluster", projection.Commit(sys, p3, uint64(row.Source)), is(place.ErrStale))
	refuses(w, "mutation with no cluster", projection.Commit(sys, store.Prepared{Repository: repo, Owner: w.alice, Source: row.Source,
		Turn: place.Turn{Complete: true, Mutations: []place.Mutation{{}}}}, uint64(row.Source)), is(place.ErrIncomplete))
}

// With geocoding enabled a complete publish requests the resolution at the
// settings revision, and new clusters wait (pending, no provider).
func TestCompletePublishRequestsResolution(t *testing.T) {
	w := newWorld(t)
	w.enable()
	// The settings change itself requested one at revision 2; settle it.
	w.exec(`DELETE FROM location_resolution_pipeline_state`)
	w.photo(w.alice, "a.jpg", tokyoLat, tokyoLon)
	w.project(w.alice)
	row := view(w, resolution.Row())
	if row == nil || row.Source != 2 || row.Version != 1 || row.Applied != 0 || place.ResolutionOf(row) != place.ResolutionPending {
		t.Fatalf("resolution row %+v", row)
	}
	c := view(w, clusters.List(owner.Of(w.alice), store.ListQuery{Limit: 100})).Clusters
	if len(c) != 1 || c[0].Status != place.ClusterPending || c[0].Provider != nil {
		t.Errorf("cluster %+v", c)
	}
	// A second publish asks again: the version moves on.
	w.photo(w.alice, "b.jpg", eiffelLat, eiffelLon)
	w.project(w.alice)
	if row = view(w, resolution.Row()); row.Version != 2 {
		t.Errorf("version %d", row.Version)
	}
}

// rebuild-request: a receipt waits for the revisions the request moved the
// scopes to and completes when they publish; a request that matches no scope
// completes at once; the owner scope limits it; a terminal error is cleared.
func TestRequestRebuild(t *testing.T) {
	w := newWorld(t)
	w.photo(w.alice, "a.jpg", tokyoLat, tokyoLon)
	w.photo(w.bob, "b.jpg", louvreLat, louvreLon)
	w.project(w.alice)
	w.project(w.bob)
	aliceRev := view(w, projection.Row(sys, w.repo[w.alice], w.alice)).Source

	r := must(w, projection.RequestRebuild(owner.Everyone(), ""))
	if r.Scopes != 2 || r.Receipt.IsZero() {
		t.Fatalf("rebuilt %+v", r)
	}
	if w.count(`SELECT count(*) FROM catalog_operation_receipts WHERE kind = 'rebuild' AND subject_id = 'all' AND state = 'pending'`) != 1 {
		t.Error("no pending rebuild receipt for all")
	}
	if got := view(w, projection.Row(sys, w.repo[w.alice], w.alice)); got.Source != aliceRev+1 || place.ProjectionOf(got) != place.ProjectionDirty {
		t.Errorf("alice's scope after the request: %+v", got)
	}
	if w.count(`SELECT count(*) FROM location_projection_receipt_scopes`) != 2 {
		t.Error("the receipt is not linked to both scopes")
	}
	// One scope published: the receipt still waits; both: it completes.
	w.project(w.alice)
	if w.count(`SELECT count(*) FROM catalog_operation_receipts WHERE state = 'pending'`) != 1 {
		t.Error("the receipt completed before every scope published")
	}
	w.project(w.bob)
	if n := w.count(`SELECT count(*) FROM catalog_operation_receipts WHERE state = 'completed' AND applied_version = desired_version`); n != 1 {
		t.Errorf("completed receipts = %d", n)
	}

	// A Repository filter that names no scope: accepted and completed at once.
	r = must(w, projection.RequestRebuild(owner.Everyone(), id.Nth(77).String()))
	if r.Scopes != 0 {
		t.Errorf("unknown repository: %+v", r)
	}
	if w.count(`SELECT count(*) FROM catalog_operation_receipts WHERE subject_id = ?1 AND state = 'completed'`, id.Nth(77).String()) != 1 {
		t.Error("an unknown repository's receipt did not complete")
	}
	// The owner scope: bob's request moves bob's scope only; the invalid scope none.
	before := view(w, projection.Row(sys, w.repo[w.alice], w.alice)).Source
	if r = must(w, projection.RequestRebuild(owner.Of(w.bob), "")); r.Scopes != 1 {
		t.Errorf("bob: %+v", r)
	}
	if view(w, projection.Row(sys, w.repo[w.alice], w.alice)).Source != before {
		t.Error("bob's request moved alice's scope")
	}
	if r = must(w, projection.RequestRebuild(owner.Scope{}, "")); r.Scopes != 0 {
		t.Errorf("invalid scope: %+v", r)
	}
	// A terminal error is cleared by the request (terminal-failed x rebuild-request).
	row := view(w, projection.Row(sys, w.repo[w.alice], w.alice))
	w.exec(`UPDATE location_projection_state SET terminal_error = 'boom', published_revision = 0 WHERE owner_id = ?1`, int64(w.alice))
	must(w, projection.RequestRebuild(owner.Of(w.alice), w.repo[w.alice].String()))
	if got := view(w, projection.Row(sys, w.repo[w.alice], w.alice)); got.TerminalError != "" || got.Source != row.Source+1 || place.ProjectionOf(got) != place.ProjectionDirty {
		t.Errorf("after the request: %+v", got)
	}
}

// terminal-failure, retry and mark-dirty, each cell.
func TestTerminalFailureRetryAndMarkDirty(t *testing.T) {
	w := newWorld(t)
	repo, user := w.repo[w.alice], w.alice
	// Absent: terminal-failure refused, retry and mark-dirty change nothing.
	refuses(w, "terminal on absent", projection.Fail(sys, repo, user, 1, "x"), tableRefusal)
	if moved := unchanged(w, "mark-dirty on absent", projection.MarkDirty(sys, repo, user)); moved {
		t.Error("mark-dirty moved an absent row")
	}
	if n := unchanged(w, "retry on absent", projection.Retry(sys, 10)); n != 0 {
		t.Errorf("retry accepted %d", n)
	}
	w.photo(w.alice, "a.jpg", tokyoLat, tokyoLon)
	src := view(w, projection.Row(sys, repo, user)).Source
	// dirty: the error is recorded; a delivery of another revision finds the
	// row moved on, keeps it dirty and writes nothing (amendment 495).
	unchanged(w, "terminal at another revision", projection.Fail(sys, repo, user, src+5, "x"))
	if row := view(w, projection.Row(sys, repo, user)); row.TerminalError != "" || place.ProjectionOf(row) != place.ProjectionDirty {
		t.Fatalf("after a moved delivery: %+v", row)
	}
	if _, err := do(w, projection.Fail(sys, repo, user, src, "")); !errors.Is(err, place.ErrIncomplete) {
		t.Errorf("terminal with no message: %v", err)
	}
	must(w, projection.Fail(sys, repo, user, src, "boom"))
	if row := view(w, projection.Row(sys, repo, user)); row.TerminalError != "boom" || place.ProjectionOf(row) != place.ProjectionTerminalFailed {
		t.Fatalf("%+v", row)
	}
	if w.snapshot() == "" {
		t.Fatal("snapshot")
	}
	// terminal-failed: a moved delivery writes nothing; the error is
	// overwritten at the revision, the scheduler skips it.
	unchanged(w, "terminal-failed at another revision", projection.Fail(sys, repo, user, src+5, "x"))
	must(w, projection.Fail(sys, repo, user, src, "again"))
	if row := view(w, projection.Row(sys, repo, user)); row.TerminalError != "again" {
		t.Fatalf("overwrite: %+v", row)
	}
	if plan := view(w, projection.Derive(sys, 10)); len(plan.Due) != 0 {
		t.Errorf("a terminal-failed scope is derived: %+v", plan)
	}
	// retry: cleared without moving the source revision.
	if n := must(w, projection.Retry(owner.Of(w.bob), 10)); n != 0 {
		t.Errorf("bob retried alice's scope: %d", n)
	}
	if n := must(w, projection.Retry(sys, 10)); n != 1 {
		t.Errorf("retry accepted %d", n)
	}
	if row := view(w, projection.Row(sys, repo, user)); row.TerminalError != "" || row.Source != src || place.ProjectionOf(row) != place.ProjectionDirty {
		t.Fatalf("after retry: %+v", row)
	}
	// clean: terminal-failure refuses, retry and mark-dirty as specified.
	w.project(user)
	refuses(w, "terminal on clean", projection.Fail(sys, repo, user, src, "x"), tableRefusal)
	if n := unchanged(w, "retry on clean", projection.Retry(sys, 10)); n != 0 {
		t.Errorf("retry on a clean row accepted %d", n)
	}
	if !must(w, projection.MarkDirty(sys, repo, user)) {
		t.Error("mark-dirty did not move a clean row")
	}
	if row := view(w, projection.Row(sys, repo, user)); row.Source != src+1 || place.ProjectionOf(row) != place.ProjectionDirty {
		t.Errorf("after mark-dirty: %+v", row)
	}
	// mark-dirty on terminal-failed clears the error.
	must(w, projection.Fail(sys, repo, user, src+1, "boom"))
	must(w, projection.MarkDirty(sys, repo, user))
	if row := view(w, projection.Row(sys, repo, user)); row.TerminalError != "" || row.Source != src+2 {
		t.Errorf("mark-dirty on terminal-failed: %+v", row)
	}
	// A scope the caller does not see is absent to it.
	refuses(w, "terminal as bob", projection.Fail(owner.Of(w.bob), repo, user, src+2, "x"), tableRefusal)
}

// Derive is the scheduler's query: dirty scopes with no terminal error, as
// location deliveries at their source revision, in the group the dispatcher
// routes.
func TestProjectionDerive(t *testing.T) {
	w := newWorld(t)
	w.photo(w.alice, "a.jpg", tokyoLat, tokyoLon)
	plan := view(w, projection.Derive(sys, 10))
	if len(plan.Due) != 1 {
		t.Fatalf("plan %+v", plan)
	}
	in := plan.Due[0]
	row := view(w, projection.Row(sys, w.repo[w.alice], w.alice))
	k := place.LocationKey{Repository: w.repo[w.alice], Owner: w.alice, Source: row.Source}
	if in.Kind != place.Kind || in.Group != place.GroupLocation || in.Key != k.String() || in.Priority != states.Background || !states.KnownRoute(in.Kind, in.Group) {
		t.Errorf("insert %+v want key %s", in, k)
	}
	if got, err := place.ParseLocationKey(in.Key); err != nil || got != k {
		t.Errorf("key round trip: %+v %v", got, err)
	}
	w.project(w.alice)
	if plan = view(w, projection.Derive(sys, 10)); len(plan.Due) != 0 {
		t.Errorf("a published scope is derived: %+v", plan)
	}
	if plan = view(w, projection.Derive(owner.Scope{}, 10)); len(plan.Due) != 0 {
		t.Error("the invalid scope derived work")
	}
}

// Amendment 495: a delivery derived at a source revision the row has since
// moved past (mark-dirty after the derivation) keeps the row dirty and
// writes no terminal error.
func TestProjectionFailMovedRow(t *testing.T) {
	w := newWorld(t)
	repo, user := w.repo[w.alice], w.alice
	w.photo(w.alice, "a.jpg", tokyoLat, tokyoLon)
	derived := view(w, projection.Row(sys, repo, user)).Source
	if !must(w, projection.MarkDirty(sys, repo, user)) {
		t.Fatal("mark-dirty did not move the row")
	}
	before := view(w, projection.Row(sys, repo, user))
	unchanged(w, "terminal of the earlier revision", projection.Fail(sys, repo, user, derived, "x"))
	after := view(w, projection.Row(sys, repo, user))
	if *after != *before || after.TerminalError != "" || place.ProjectionOf(after) != place.ProjectionDirty {
		t.Errorf("before %+v, after %+v", before, after)
	}
}
