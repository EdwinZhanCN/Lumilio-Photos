package store_test

import (
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/place"
	"lumilio.dev/server/internal/place/store"
	"lumilio.dev/server/internal/work/states"
)

func TestResolutionRequestEveryState(t *testing.T) {
	w := newWorld(t)
	// Absent -> pending: version 1 at the revision, nothing applied.
	must(w, resolution.RequestWrite(3))
	row := view(w, resolution.Row())
	if row.Source != 3 || row.Version != 1 || row.Applied != 0 || place.ResolutionOf(row) != place.ResolutionPending {
		t.Fatalf("Absent x request: %+v", row)
	}
	// pending -> pending: the larger revision, version + 1.
	must(w, resolution.RequestWrite(2))
	if row = view(w, resolution.Row()); row.Source != 3 || row.Version != 2 {
		t.Fatalf("pending x request: %+v", row)
	}
	must(w, resolution.RequestWrite(5))
	if row = view(w, resolution.Row()); row.Source != 5 || row.Version != 3 {
		t.Fatalf("a later revision: %+v", row)
	}
	// applied -> pending.
	w.exec(`UPDATE location_resolution_pipeline_state SET applied_revision = projection_version`)
	must(w, resolution.RequestWrite(5))
	if row = view(w, resolution.Row()); place.ResolutionOf(row) != place.ResolutionPending || row.Version != 4 {
		t.Fatalf("applied x request: %+v", row)
	}
	// terminal-failed -> pending, the error cleared.
	w.exec(`UPDATE location_resolution_pipeline_state SET terminal_error = 'boom'`)
	must(w, resolution.RequestWrite(5))
	if row = view(w, resolution.Row()); row.TerminalError != "" || place.ResolutionOf(row) != place.ResolutionPending {
		t.Fatalf("terminal-failed x request: %+v", row)
	}
	refuses(w, "no revision", resolution.RequestWrite(0), is(place.ErrIncomplete))
}

// A world with geocoding enabled and three pending clusters of alice.
func pendingWorld(t *testing.T) (*world, map[string]string) {
	t.Helper()
	w := newWorld(t)
	w.enable()
	w.photo(w.alice, "tokyo.jpg", tokyoLat, tokyoLon)
	w.photo(w.alice, "louvre.jpg", louvreLat, louvreLon)
	w.photo(w.alice, "eiffel.jpg", eiffelLat, eiffelLon)
	w.project(w.alice)
	ids := map[string]string{}
	for _, c := range view(w, clusters.List(owner.Of(w.alice), store.ListQuery{Limit: 10})).Clusters {
		ids[c.Geohash] = c.ID
	}
	if len(ids) != 3 {
		t.Fatalf("clusters %v", ids)
	}
	return w, ids
}

func (w *world) cluster(cluster string) place.Cluster {
	w.t.Helper()
	for _, c := range view(w, clusters.List(owner.System(), store.ListQuery{Limit: 100})).Clusters {
		if c.ID == cluster {
			return c
		}
	}
	w.t.Fatalf("no cluster %s", cluster)
	return place.Cluster{}
}

func clusterID(w *world, s string) store.Resolved {
	id, err := parse(s)
	if err != nil {
		w.t.Fatal(err)
	}
	return store.Resolved{Cluster: id}
}

// The cells of location-cluster-geocode that a batch raises, and the
// commit cells of location-resolution-pipeline: partial, complete, stale,
// duplicate, disabled.
func TestResolutionCommitBatches(t *testing.T) {
	w, ids := pendingWorld(t)
	row := view(w, resolution.Row())
	rev, ver := int64(row.Source), row.Version
	at := w.now

	mk := func(geohash string, ev place.ClusterEvent) store.Resolved {
		r := clusterID(w, ids[geohash])
		r.Geohash, r.Latitude, r.Longitude, r.Event = geohash, 1, 2, ev
		r.SourceKey, r.Provider, r.Language = "sk", "nominatim", "en"
		return r
	}
	hit := mk("xn76ggr", place.ClusterOnCacheHit)
	hit.Label, hit.City, hit.Country = str("Tokyo Tower"), str("Tokyo"), str("Japan")
	ok := mk("u09tvny", place.ClusterOnProviderOk)
	ok.Label, ok.City, ok.Country, ok.Raw = str("Louvre, Paris"), str("Paris"), str("France"), []byte(`{"display_name":"Louvre, Paris"}`)
	retry := mk("u09tunq", place.ClusterOnProviderRetryable)
	retry.Attempts, retry.Next = 2, at.Add(10*time.Second)

	// apply-partial: items written, the row stays pending.
	res := must(w, resolution.Commit(sys, store.PreparedResolution{Revision: rev, Items: []store.Resolved{hit, ok, retry}}, ver))
	if res.Outcome != place.CommitApplied || res.Event != string(place.ResolutionOnApplyPartial) {
		t.Fatalf("partial: %+v", res)
	}
	if c := w.cluster(ids["xn76ggr"]); c.Status != place.ClusterCached || c.Label == nil || *c.Label != "Tokyo Tower" || c.Provider == nil || *c.Provider != "nominatim" || c.GeocodedAt == nil {
		t.Errorf("cache-hit: %+v", c)
	}
	if c := w.cluster(ids["u09tvny"]); c.Status != place.ClusterResolved || c.City == nil || *c.City != "Paris" {
		t.Errorf("provider-ok: %+v", c)
	}
	if n := w.count(`SELECT geocode_attempt_count FROM location_clusters WHERE cluster_id = ?1`, ids["u09tunq"]); n != 2 {
		t.Errorf("attempts = %d", n)
	}
	if c := w.cluster(ids["u09tunq"]); c.Status != place.ClusterPending {
		t.Errorf("provider-retryable: %+v", c)
	}
	if next := w.count(`SELECT geocode_next_attempt_at FROM location_clusters WHERE cluster_id = ?1`, ids["u09tunq"]); next != at.Add(10*time.Second).UnixMicro() {
		t.Errorf("next attempt %d", next)
	}
	if got := view(w, cache.Get("sk", "u09tvny", "nominatim", "en", at)); got == nil || *got.Label != "Louvre, Paris" || string(got.Raw) != `{"display_name":"Louvre, Paris"}` || !got.ExpiresAt.Equal(at.Add(place.CacheTTL)) {
		t.Errorf("cache %+v", got)
	}
	if view(w, cache.Get("sk", "xn76ggr", "nominatim", "en", at)) != nil {
		t.Error("a cache hit wrote the cache")
	}
	if r := view(w, resolution.Row()); place.ResolutionOf(r) != place.ResolutionPending || r.Applied != 0 {
		t.Errorf("row %+v", r)
	}
	// The schedule: one cluster waits for its backoff and none is eligible.
	if p := view(w, clusters.Pending(sys, at, 10)); len(p) != 0 {
		t.Errorf("pending before the backoff: %+v", p)
	}
	if s := view(w, clusters.Schedule(sys)); s.Pending != 1 || !s.Next.Equal(at.Add(10*time.Second)) {
		t.Errorf("schedule %+v", s)
	}
	if p := view(w, clusters.Pending(sys, at.Add(11*time.Second), 10)); len(p) != 1 || p[0].Attempts != 2 || p[0].Geohash != "u09tunq" {
		t.Errorf("pending after the backoff: %+v", p)
	}

	// Cells that refuse: a result for a cluster that is no longer pending
	// (the cached one) or gone is ignored (E131), the rest of the batch applies.
	gone := mk("u09tunq", place.ClusterOnProviderOk)
	gone.Cluster = w.newID()
	again := mk("xn76ggr", place.ClusterOnProviderOk)
	again.Label = str("overwritten?")
	fatal := mk("u09tunq", place.ClusterOnProviderFatal)
	fatal.Attempts = 8
	res = must(w, resolution.Commit(sys, store.PreparedResolution{Revision: rev, Items: []store.Resolved{gone, again, fatal}, Complete: true}, ver))
	if res.Outcome != place.CommitApplied || res.Event != string(place.ResolutionOnApplyComplete) {
		t.Fatalf("complete: %+v", res)
	}
	if c := w.cluster(ids["xn76ggr"]); c.Status != place.ClusterCached || *c.Label != "Tokyo Tower" {
		t.Errorf("a resolved result overwrote a cached cluster: %+v", c)
	}
	if c := w.cluster(ids["u09tunq"]); c.Status != place.ClusterFailed {
		t.Errorf("provider-fatal: %+v", c)
	}
	if n := w.count(`SELECT count(*) FROM location_clusters WHERE cluster_id = ?1`, gone.Cluster.String()); n != 0 {
		t.Error("a result made a cluster")
	}
	if r := view(w, resolution.Row()); place.ResolutionOf(r) != place.ResolutionApplied {
		t.Errorf("row %+v", r)
	}

	// commit-duplicate: the same batch again changes nothing.
	d := unchanged(w, "duplicate", resolution.Commit(sys, store.PreparedResolution{Revision: rev, Items: []store.Resolved{ok}, Complete: true}, ver))
	if d.Outcome != place.CommitDuplicate {
		t.Errorf("duplicate: %+v", d)
	}
}

func TestResolutionCommitStaleCells(t *testing.T) {
	w, ids := pendingWorld(t)
	row := view(w, resolution.Row())
	rev, ver := int64(row.Source), row.Version
	item := clusterID(w, ids["xn76ggr"])
	item.Event, item.Label, item.Provider, item.SourceKey, item.Language, item.Geohash = place.ClusterOnProviderOk, str("x"), "nominatim", "sk", "en", "xn76ggr"
	batch := func(r int64) store.PreparedResolution {
		return store.PreparedResolution{Revision: r, Items: []store.Resolved{item}, Complete: true}
	}
	// A claim at another revision or version of the row.
	if res := unchanged(w, "revision", resolution.Commit(sys, batch(rev+1), ver)); res.Outcome != place.CommitStale || res.Event != string(place.ResolutionOnCommitStale) {
		t.Errorf("revision: %+v", res)
	}
	if res := unchanged(w, "version", resolution.Commit(sys, batch(rev), ver+1)); res.Outcome != place.CommitStale {
		t.Errorf("version: %+v", res)
	}
	// The geocoding settings moved on after the batch was prepared.
	w.exec(`UPDATE place_geocoding SET revision = revision + 1`)
	if res := unchanged(w, "settings moved", resolution.Commit(sys, batch(rev), ver)); res.Outcome != place.CommitStale {
		t.Errorf("settings: %+v", res)
	}
	w.exec(`UPDATE place_geocoding SET revision = revision - 1`)
	// A terminal-failed row ignores the batch.
	must(w, resolution.Fail(uint64(rev), ver, "boom"))
	if res := unchanged(w, "terminal", resolution.Commit(sys, batch(rev), ver)); res.Outcome != place.CommitStale || res.Event != string(place.ResolutionOnApplyComplete) {
		t.Errorf("terminal: %+v", res)
	}
	// Absent: a catalog with no resolution row.
	w.exec(`DELETE FROM location_resolution_pipeline_state`)
	if res := unchanged(w, "absent", resolution.Commit(sys, batch(rev), ver)); res.Outcome != place.CommitStale {
		t.Errorf("absent: %+v", res)
	}
	// An unsupported event is refused whole.
	must(w, resolution.RequestWrite(uint64(rev)))
	row = view(w, resolution.Row())
	bad := item
	bad.Event = place.ClusterOnSourceChanged
	refuses(w, "unsupported event", resolution.Commit(sys, store.PreparedResolution{Revision: rev, Items: []store.Resolved{item, bad}, Complete: true}, row.Version), is(place.ErrIncomplete))
	refuses(w, "no version", resolution.Commit(sys, batch(rev), 0), is(place.ErrIncomplete))
	noID := item
	noID.Cluster = id.ID{}
	refuses(w, "no cluster", resolution.Commit(sys, store.PreparedResolution{Revision: rev, Items: []store.Resolved{noID}, Complete: true}, row.Version), is(place.ErrIncomplete))
}

// apply-disabled is taken only at the claimed revision; a settings revision
// that moved is commit-stale whether or not geocoding is enabled (legacy:
// places/service.go:892-899), and no item is written.
func TestResolutionCommitWhileDisabled(t *testing.T) {
	w, ids := pendingWorld(t)
	row := view(w, resolution.Row())
	rev, ver := int64(row.Source), row.Version
	// The administrator disables geocoding after the batch was prepared: the
	// revision moved on and nothing requested a resolution, so the batch is stale.
	must(w, geocoding.Set(sys, place.DefaultGeocoding()))
	item := clusterID(w, ids["xn76ggr"])
	item.Event, item.Label, item.Provider, item.SourceKey, item.Language, item.Geohash = place.ClusterOnProviderOk, str("x"), "nominatim", "sk", "en", "xn76ggr"
	before := w.digest("location_clusters")
	res := must(w, resolution.Commit(sys, store.PreparedResolution{Revision: rev, Items: []store.Resolved{item}}, ver))
	if res.Outcome != place.CommitStale || res.Event != string(place.ResolutionOnCommitStale) {
		t.Fatalf("moved while disabled: %+v", res)
	}
	if r := view(w, resolution.Row()); place.ResolutionOf(r) != place.ResolutionPending {
		t.Errorf("row %+v", r)
	}
	// A batch at the claimed revision advances the row and writes nothing.
	now := view(w, geocoding.Get()).Revision
	must(w, resolution.RequestWrite(uint64(now)))
	row = view(w, resolution.Row())
	res = must(w, resolution.Commit(sys, store.PreparedResolution{Revision: now, Items: []store.Resolved{item}}, row.Version))
	if res.Outcome != place.CommitApplied || res.Event != string(place.ResolutionOnApplyDisabled) {
		t.Fatalf("disabled: %+v", res)
	}
	if w.digest("location_clusters") != before || w.count(`SELECT count(*) FROM reverse_geocode_cache`) != 0 {
		t.Error("a disabled commit wrote clusters or the cache")
	}
	if r := view(w, resolution.Row()); place.ResolutionOf(r) != place.ResolutionApplied {
		t.Errorf("row %+v", r)
	}
}

// Derive returns an item only while the row's source revision is the geocoding
// revision (amendment 440): a disable leaves the row pending and not due; a
// re-enable requests at the new revision and the row is due again.
func TestResolutionDeriveFollowsTheGeocodingRevision(t *testing.T) {
	w := newWorld(t)
	r := w.enable()
	rev := r.Settings.Revision
	plan := view(w, resolution.Derive())
	if len(plan.Due) != 1 || plan.Due[0].Key != (place.ResolutionKey{Source: rev, Version: 1}).String() {
		t.Fatalf("at the request: %+v", plan)
	}
	must(w, geocoding.Set(sys, place.DefaultGeocoding()))
	if row := view(w, resolution.Row()); place.ResolutionOf(row) != place.ResolutionPending || int64(row.Source) != rev {
		t.Fatalf("row after disable %+v", row)
	}
	if plan := view(w, resolution.Derive()); len(plan.Due) != 0 {
		t.Errorf("a pending row behind the revision is derived: %+v", plan)
	}
	r = w.enable()
	plan = view(w, resolution.Derive())
	if len(plan.Due) != 1 || plan.Due[0].Key != (place.ResolutionKey{Source: r.Settings.Revision, Version: 2}).String() {
		t.Errorf("after re-enable: %+v (revision %d)", plan, r.Settings.Revision)
	}
}

func TestResolutionFailAndRetryCells(t *testing.T) {
	w := newWorld(t)
	refuses(w, "terminal on absent", resolution.Fail(1, 1, "x"), tableRefusal)
	if ok := unchanged(w, "retry on absent", db1(resolution.RetryTerminal)); ok {
		t.Error("retry accepted an absent row")
	}
	must(w, resolution.RequestWrite(4))
	// A delivery of another revision or version finds the row moved on, keeps
	// it pending and writes nothing (amendment 495).
	unchanged(w, "terminal at another version", resolution.Fail(4, 9, "x"))
	unchanged(w, "terminal at another revision", resolution.Fail(3, 1, "x"))
	if row := view(w, resolution.Row()); row.TerminalError != "" || place.ResolutionOf(row) != place.ResolutionPending {
		t.Fatalf("after a moved delivery: %+v", row)
	}
	if _, err := do(w, resolution.Fail(4, 1, "")); err == nil {
		t.Error("terminal with no message accepted")
	}
	if ok := unchanged(w, "retry on pending", db1(resolution.RetryTerminal)); ok {
		t.Error("retry accepted a pending row")
	}
	must(w, resolution.Fail(4, 1, "boom"))
	if plan := view(w, resolution.Derive()); len(plan.Due) != 0 {
		t.Errorf("a terminal-failed row is derived: %+v", plan)
	}
	unchanged(w, "terminal-failed at another version", resolution.Fail(4, 9, "x"))
	must(w, resolution.Fail(4, 1, "again")) // overwrite
	if row := view(w, resolution.Row()); row.TerminalError != "again" {
		t.Errorf("%+v", row)
	}
	if ok := must(w, db1(resolution.RetryTerminal)); !ok {
		t.Error("retry did not accept the terminal-failed row")
	}
	if row := view(w, resolution.Row()); row.TerminalError != "" || row.Version != 2 || row.Source != 4 {
		t.Errorf("after retry: %+v", row)
	}
	w.exec(`UPDATE location_resolution_pipeline_state SET applied_revision = projection_version`)
	refuses(w, "terminal on applied", resolution.Fail(4, 2, "x"), tableRefusal)
	if ok := unchanged(w, "retry on applied", db1(resolution.RetryTerminal)); ok {
		t.Error("retry accepted an applied row")
	}
}

func TestResolutionDerive(t *testing.T) {
	w := newWorld(t)
	if plan := view(w, resolution.Derive()); len(plan.Due) != 0 {
		t.Errorf("absent row derived: %+v", plan)
	}
	w.exec(`INSERT INTO place_geocoding (id, provider, nominatim_endpoint, language, user_agent, revision, updated_at) VALUES (1, 'disabled', 'https://x.example.org/r', 'en', 'ua', 7, 0)`)
	must(w, resolution.RequestWrite(7))
	plan := view(w, resolution.Derive())
	if len(plan.Due) != 1 {
		t.Fatalf("%+v", plan)
	}
	in := plan.Due[0]
	if in.Kind != place.Kind || in.Group != place.GroupResolution || in.Key != (place.ResolutionKey{Source: 7, Version: 1}).String() || in.Priority != states.Background || !states.KnownRoute(in.Kind, in.Group) {
		t.Errorf("insert %+v", in)
	}
	if k, err := place.ParseResolutionKey(in.Key); err != nil || k.Source != 7 || k.Version != 1 {
		t.Errorf("key %+v %v", k, err)
	}
	w.exec(`UPDATE location_resolution_pipeline_state SET applied_revision = projection_version`)
	if plan = view(w, resolution.Derive()); len(plan.Due) != 0 {
		t.Errorf("applied row derived: %+v", plan)
	}
}

// Amendment 495: a delivery derived at a version the row has since moved
// past (a request after the derivation) keeps the row pending and writes no
// terminal error.
func TestResolutionFailMovedRow(t *testing.T) {
	w := newWorld(t)
	must(w, resolution.RequestWrite(4))
	derived := view(w, resolution.Row())
	must(w, resolution.RequestWrite(4))
	before := view(w, resolution.Row())
	if before.Version == derived.Version {
		t.Fatalf("the request did not move the version: %+v", before)
	}
	unchanged(w, "terminal of the earlier version", resolution.Fail(derived.Source, derived.Version, "x"))
	if after := view(w, resolution.Row()); *after != *before || place.ResolutionOf(after) != place.ResolutionPending {
		t.Errorf("before %+v, after %+v", before, after)
	}
}
