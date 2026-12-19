package compose_test

import (
	"testing"
	"time"

	"lumilio.dev/server/internal/sidecar/compose"
)

// EarliestDeferred is the statement Drain.Plan ran before it moved to
// queries.sql: with no deferred work, an Asset deferred, a removal deferred
// sooner, and at instants on either side of each retry, both answer the same.
func TestEarliestDeferredIsTheOldStatement(t *testing.T) {
	w := newWorld(t)
	same := func(step string, at time.Time) {
		t.Helper()
		got := view(w, compose.EarliestDeferredOldAndNew(at))
		if got[0].Valid != got[1].Valid || !got[0].Equal(got[1].Time) {
			t.Fatalf("%s at %v: old %+v, new %+v", step, at, got[0], got[1])
		}
	}
	same("empty", w.now)
	in := w.photo("a.jpg")
	w.rate(in.Asset, 3)
	same("queued", w.now)
	retry := w.now.Add(time.Minute)
	if !must(w, deferAsset(in.Asset, 1, retry)) {
		t.Fatal("not deferred")
	}
	read := w.queueRemoval("gone.jpg")
	must(w, compose.Drain{}.Acknowledge(compose.Pass{Removals: []compose.RemovalDone{{Repository: w.r1, Path: "gone.jpg", UpdatedAt: read, Retry: 10 * time.Second}}}))
	soon := w.now.Add(10 * time.Second)
	for _, at := range []time.Time{w.now, soon.Add(-time.Microsecond), soon, retry.Add(-time.Microsecond), retry, retry.Add(time.Hour)} {
		same("deferred", at)
	}
	if got := view(w, compose.EarliestDeferredOldAndNew(w.now)); !got[1].Valid || !got[1].Equal(soon) {
		t.Fatalf("the earliest is %+v, want %v", got[1], soon)
	}
}
