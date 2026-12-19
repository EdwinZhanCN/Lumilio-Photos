package compose_test

import (
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/sidecar"
	"lumilio.dev/server/internal/sidecar/compose"
	"lumilio.dev/server/internal/sidecar/store"
)

var drain = compose.Drain{}

// plan is the deriver's read at the world's clock: whether the one delivery is
// named and the instant the next deferred work falls due.
func (w *world) plan() (due bool, next time.Time) {
	w.t.Helper()
	return w.planAt(w.now)
}

func (w *world) planAt(now time.Time) (due bool, next time.Time) {
	w.t.Helper()
	p := view(w, drain.Plan(now))
	if len(p.Due) > 1 {
		w.t.Fatalf("the plan names %d deliveries", len(p.Due))
	}
	if len(p.Due) == 1 {
		if got := p.Due[0]; got.Kind != compose.Kind || got.Group != compose.Group || got.Key != compose.DrainKey {
			w.t.Fatalf("the delivery is %+v", got)
		}
	}
	return len(p.Due) == 1, p.Next
}

func (w *world) acknowledge(p compose.Pass) compose.Acknowledged {
	w.t.Helper()
	return must(w, drain.Acknowledge(p))
}

// entryOf is the only entry of an Asset.
func (w *world) entryOf(a id.ID) store.Target {
	w.t.Helper()
	ts := view(w, entries.ForAsset(a))
	if len(ts) != 1 {
		w.t.Fatalf("%d entries", len(ts))
	}
	return ts[0]
}

// DESIGN 7.3: the delivery is named while an Asset or a removal is due, and the
// next instant is the earliest retry of work that is deferred.
func TestPlanNamesTheDeliveryAndTheNextInstant(t *testing.T) {
	w := newWorld(t)
	if due, next := w.plan(); due || !next.IsZero() {
		t.Fatalf("an empty catalog: due %v next %v", due, next)
	}
	in := w.photo("a.jpg")
	if due, _ := w.plan(); due {
		t.Fatal("an Asset nobody changed is due")
	}
	w.rate(in.Asset, 3)
	if due, next := w.plan(); !due || !next.IsZero() {
		t.Fatalf("a queued Asset: due %v next %v", due, next)
	}
	// deferred x E4: not due, and its instant is the plan's next
	retry := w.now.Add(time.Minute)
	if !must(w, deferAsset(in.Asset, 1, retry)) {
		t.Fatal("not deferred")
	}
	if due, next := w.plan(); due || !next.Equal(retry) {
		t.Fatalf("a deferred Asset: due %v next %v", due, next)
	}
	// a removal deferred sooner is the earliest
	soon := w.now.Add(5 * time.Second)
	read := w.queueRemoval("gone.jpg")
	must(w, compose.Drain{}.Acknowledge(compose.Pass{Removals: []compose.RemovalDone{{Repository: w.r1, Path: "gone.jpg", UpdatedAt: read, Retry: 5 * time.Second}}}))
	if due, next := w.plan(); due || !next.Equal(soon) {
		t.Fatalf("a deferred removal: due %v next %v", due, next)
	}
	// E5: time passes and both are due again, nothing is later
	w.tick(2 * time.Minute)
	if due, next := w.plan(); !due || !next.IsZero() {
		t.Fatalf("after the retries: due %v next %v", due, next)
	}
}

// asset-sidecar-outbox waiting: an Asset whose entries all sit in a Repository
// that is not active is not due, and no instant is waited for.
func TestPlanDoesNotNameAWaitingAsset(t *testing.T) {
	w := newWorld(t)
	in := w.photo("a.jpg")
	w.rate(in.Asset, 1)
	w.offline(w.r1)
	if got := w.outboxState(in.Asset); got != sidecar.OutboxWaiting {
		t.Fatalf("state %v", got)
	}
	if due, next := w.plan(); due || !next.IsZero() {
		t.Fatalf("waiting: due %v next %v", due, next)
	}
	w.online(w.r1)
	if due, _ := w.plan(); !due {
		t.Fatal("the Repository is active again and the Asset is not due")
	}
}

// Amendment 442: the acknowledgement writes the batch's records and then takes
// E3 from the state they left, in one transaction.
func TestAcknowledgeRecordsThenPublishes(t *testing.T) {
	w := newWorld(t)
	in := w.photo("a.jpg")
	w.rate(in.Asset, 4)
	tg := w.entryOf(in.Asset)
	n := w.acknowledge(compose.Pass{Assets: []compose.AssetDone{{Asset: in.Asset, Revision: 1, Entries: []compose.EntryDone{{Entry: tg.Entry, Path: tg.Path}}}}})
	if n.Recorded != 1 || n.Published != 1 {
		t.Fatalf("%+v", n)
	}
	if got := w.outboxState(in.Asset); got != sidecar.OutboxPublished {
		t.Fatalf("state %v", got)
	}
	if got := view(w, entries.State(tg.Entry)); got != sidecar.EntryCurrent {
		t.Fatalf("record %v", got)
	}
	if due, _ := w.plan(); due {
		t.Fatal("a published Asset is due")
	}
}

// due x E3, case (c): the records are already up to date and the row is not yet
// acknowledged (Outbox.Due never lists it); the acknowledgement of a pass that
// reached no entry publishes it, as the old AcknowledgeTx did.
func TestAcknowledgePublishesARowWhoseEntriesAreAlreadyUpToDate(t *testing.T) {
	w := newWorld(t)
	in := w.photo("a.jpg")
	w.rate(in.Asset, 2)
	w.brought(in.Asset, 1)
	if got := w.outboxState(in.Asset); got != sidecar.OutboxDue {
		t.Fatalf("state %v", got)
	}
	if due, _ := w.plan(); due {
		t.Fatal("the drain's selection lists a row due by (c)")
	}
	n := w.acknowledge(compose.Pass{Assets: []compose.AssetDone{{Asset: in.Asset, Revision: 1}}})
	if n.Published != 1 || w.outboxState(in.Asset) != sidecar.OutboxPublished {
		t.Fatalf("%+v, state %v", n, w.outboxState(in.Asset))
	}
}

// due x E3 with a fence miss: a fact changed while the pass ran moved the
// revision, the records are behind it, and the newer revision stays queued.
func TestAcknowledgeLeavesAFactChangedDuringThePassQueued(t *testing.T) {
	w := newWorld(t)
	in := w.photo("a.jpg")
	w.rate(in.Asset, 4)
	tg := w.entryOf(in.Asset)
	w.tick(time.Second)
	w.like(in.Asset, true) // revision 2, after the drain read revision 1
	n := w.acknowledge(compose.Pass{Assets: []compose.AssetDone{{Asset: in.Asset, Revision: 1, Entries: []compose.EntryDone{{Entry: tg.Entry, Path: tg.Path}}}}})
	if n.Published != 0 || n.Waiting != 1 {
		t.Fatalf("%+v", n)
	}
	if got := w.outboxState(in.Asset); got != sidecar.OutboxDue {
		t.Fatalf("state %v", got)
	}
	if row := w.outboxRow(in.Asset); row.Revision != 2 || row.Applied != 0 {
		t.Fatalf("%+v", row)
	}
	// the record is stale against revision 2 (entry cell E1: current -> stale)
	if got := view(w, entries.State(tg.Entry)); got != sidecar.EntryStale {
		t.Fatalf("record %v", got)
	}
	if due, _ := w.plan(); !due {
		t.Fatal("the newer revision is not due")
	}
}

// E4: a Repository that was busy or failed defers its Asset; the entries reached
// before it are recorded.
func TestAcknowledgeDefersAnAssetWhoseRepositoryWasBusy(t *testing.T) {
	w := newWorld(t)
	in := w.photo("a.jpg")
	w.rate(in.Asset, 4)
	tg := w.entryOf(in.Asset)
	n := w.acknowledge(compose.Pass{Assets: []compose.AssetDone{{Asset: in.Asset, Revision: 1, Retry: sidecar.BusyRetry,
		Entries: []compose.EntryDone{{Entry: tg.Entry, Path: tg.Path}}}}})
	if n.Deferred != 1 || n.Published != 0 {
		t.Fatalf("%+v", n)
	}
	if got := w.outboxState(in.Asset); got != sidecar.OutboxDeferred {
		t.Fatalf("state %v", got)
	}
	if row := w.outboxRow(in.Asset); !row.RetryAfter.Equal(w.now.Add(sidecar.BusyRetry)) {
		t.Fatalf("%+v", row)
	}
	if got := view(w, entries.State(tg.Entry)); got != sidecar.EntryCurrent {
		t.Fatalf("record %v", got)
	}
	// E5: the retry passes; the entry is up to date, so the row is due by (c)
	// and no pass lists it; the next acknowledgement publishes it
	w.tick(sidecar.BusyRetry)
	if got := w.outboxState(in.Asset); got != sidecar.OutboxDue {
		t.Fatalf("state %v", got)
	}
}

// Amendment 442 item 1: an Asset deleted between the drain's read and its
// acknowledgement records nothing and fails nothing.
func TestAcknowledgeOfAnAssetDeletedMeanwhileWritesNothing(t *testing.T) {
	w := newWorld(t)
	in := w.photo("a.jpg")
	w.rate(in.Asset, 4)
	tg := w.entryOf(in.Asset)
	w.purge(in)
	before := w.digest("asset_sidecar_entries")
	n := w.acknowledge(compose.Pass{Assets: []compose.AssetDone{{Asset: in.Asset, Revision: 1, Entries: []compose.EntryDone{{Entry: tg.Entry, Path: tg.Path}}}}})
	if n.Recorded != 0 || n.Published != 0 {
		t.Fatalf("%+v", n)
	}
	if after := w.digest("asset_sidecar_entries"); after != before {
		t.Fatalf("records changed:\n%s\n%s", before, after)
	}
}

// asset-sidecar-removal E3 and E4 are written in the acknowledgement, under the
// updated_at fence.
func TestAcknowledgeCompletesAndDefersRemovals(t *testing.T) {
	w := newWorld(t)
	read := w.queueRemoval("a.jpg")
	w.tick(time.Second)
	w.queueRemoval("b.jpg")
	n := w.acknowledge(compose.Pass{Removals: []compose.RemovalDone{
		{Repository: w.r1, Path: "a.jpg", UpdatedAt: read},
		{Repository: w.r1, Path: "b.jpg", UpdatedAt: w.now, Retry: sidecar.FailureRetry},
	}})
	if n.Completed != 1 || n.Deferred != 1 {
		t.Fatalf("%+v", n)
	}
	if got := view(w, removals.State(w.r1, "a.jpg", w.now)); got != sidecar.RemovalAbsent {
		t.Fatalf("a: %v", got)
	}
	if got := view(w, removals.State(w.r1, "b.jpg", w.now)); got != sidecar.RemovalDeferred {
		t.Fatalf("b: %v", got)
	}
	// a path queued again during the pass stays: the fence misses
	w.tick(time.Second)
	again := w.queueRemoval("c.jpg")
	w.tick(time.Second)
	w.queueRemoval("c.jpg")
	n = w.acknowledge(compose.Pass{Removals: []compose.RemovalDone{{Repository: w.r1, Path: "c.jpg", UpdatedAt: again}}})
	if n.Completed != 0 {
		t.Fatalf("%+v", n)
	}
	if got := view(w, removals.State(w.r1, "c.jpg", w.now)); got != sidecar.RemovalQueued {
		t.Fatalf("c: %v", got)
	}
}

// A pass acknowledged twice (a delivery retried after its commit was lost to the
// caller) changes nothing the second time: every statement is fenced by the
// revision, the updated_at or the record's own revision.
func TestAcknowledgeIsIdempotent(t *testing.T) {
	w := newWorld(t)
	in := w.photo("a.jpg")
	w.rate(in.Asset, 4)
	tg := w.entryOf(in.Asset)
	read := w.queueRemoval("gone.jpg")
	pass := compose.Pass{
		Removals: []compose.RemovalDone{{Repository: w.r1, Path: "gone.jpg", UpdatedAt: read}},
		Assets:   []compose.AssetDone{{Asset: in.Asset, Revision: 1, Entries: []compose.EntryDone{{Entry: tg.Entry, Path: tg.Path}}}},
	}
	w.acknowledge(pass)
	w.tick(time.Second)
	before := w.snapshot()
	n := w.acknowledge(pass)
	if n.Published != 0 || n.Completed != 0 {
		t.Fatalf("%+v", n)
	}
	// the record is written again (its updated_at moves), nothing else
	after := w.snapshot()
	if before != after && w.digest("asset_sidecar_outbox") != extract(before, "asset_sidecar_outbox") {
		t.Errorf("the outbox changed:\n%s\n%s", before, after)
	}
}

func extract(snapshot, table string) string {
	start := table + "="
	i := strings.Index(snapshot, start)
	if i < 0 {
		return ""
	}
	rest := snapshot[i+len(start):]
	if j := strings.Index(rest, ";"); j >= 0 {
		return rest[:j]
	}
	return rest
}

// DESIGN 7.3: the plan is a function of the instant it is handed. A deferred
// Asset is the Next before its retry_after and is due at it, and the same
// holds for a removal.
func TestPlanAtAnInstant(t *testing.T) {
	w := newWorld(t)
	in := w.photo("a.jpg")
	w.rate(in.Asset, 3)
	retry := w.now.Add(time.Minute)
	if !must(w, deferAsset(in.Asset, 1, retry)) {
		t.Fatal("not deferred")
	}
	if due, next := w.planAt(retry.Add(-time.Microsecond)); due || !next.Equal(retry) {
		t.Fatalf("a microsecond before: due %v next %v", due, next)
	}
	if due, next := w.planAt(retry); !due || !next.IsZero() {
		t.Fatalf("at retry_after: due %v next %v", due, next)
	}
	read := w.queueRemoval("gone.jpg")
	must(w, compose.Drain{}.Acknowledge(compose.Pass{Removals: []compose.RemovalDone{{Repository: w.r1, Path: "gone.jpg", UpdatedAt: read, Retry: 10 * time.Second}}}))
	soon := w.now.Add(10 * time.Second)
	if due, next := w.planAt(soon.Add(-time.Microsecond)); due || !next.Equal(soon) {
		t.Fatalf("a deferred removal before: due %v next %v", due, next)
	}
	if due, _ := w.planAt(soon); !due {
		t.Fatal("the removal is not due at its retry_after")
	}
}
