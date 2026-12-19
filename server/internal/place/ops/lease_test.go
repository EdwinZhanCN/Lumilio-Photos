package ops_test

import (
	"testing"
	"time"

	assetstore "lumilio.dev/server/internal/asset/store"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/place"
	"lumilio.dev/server/internal/place/ops"
	"lumilio.dev/server/internal/place/store"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/work"
)

// steadyCatalog is the catalog of deliveries that run at once: it holds no state
// a delivery changes, so it needs no lock.
type steadyCatalog struct {
	*fakeCatalog
	settings store.Settings
	pending  []store.Pending
}

func (c steadyCatalog) Settings(wait.Deadline) (store.Settings, error) { return c.settings, nil }

func (c steadyCatalog) Pending(wait.Deadline, time.Time, int) ([]store.Pending, error) {
	return c.pending, nil
}

func (c steadyCatalog) Cached(wait.Deadline, string, string, string, string, time.Time) (*store.CacheEntry, error) {
	return nil, nil
}

func (c steadyCatalog) Schedule(wait.Deadline) (store.Schedule, error) { return store.Schedule{}, nil }

func (c steadyCatalog) CommitResolution(wait.Deadline, store.PreparedResolution, uint64) (store.CommitResult, error) {
	return store.CommitResult{Outcome: place.CommitApplied}, nil
}

// blockingGeocoder holds its first request until release opens, answers every
// other at once, and counts how many are in flight at once.
type blockingGeocoder struct {
	entered *wait.Gate
	release *wait.Gate
	state   *cell.Cell[flight]
}

type flight struct{ now, max, total int }

func (g blockingGeocoder) Reverse(dl wait.Deadline, _ place.Geocoding, _, _ float64) (place.ReverseResult, error) {
	first := cell.Do(g.state, func(f *flight) bool {
		f.now++
		f.total++
		f.max = max(f.max, f.now)
		return f.total == 1
	})
	var err error
	if first {
		g.entered.Open()
		err = g.release.Wait(dl)
	}
	cell.Do(g.state, func(f *flight) struct{} { f.now--; return struct{}{} })
	return place.ReverseResult{Label: "x"}, err
}

// Two deliveries that both need the provider never have two requests in flight
// (legacy: requestPacer.acquire, places/service.go:1093-1110). The first holds
// the provider; the second, on a deadline of 30 seconds of the fake clock, can
// only end by that deadline without having asked it anything.
func TestProviderRequestsAreOneAtATime(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC))
	cat := steadyCatalog{settings: enabled(3), pending: []store.Pending{pend(1, 1, 2, 0)}}
	geo := blockingGeocoder{entered: wait.NewGate(), release: wait.NewGate(), state: cell.New(flight{})}
	svc := ops.New(ops.Config{Catalog: cat, Clock: clk, IDs: &id.Sequence{}, Geocoder: geo})
	d := work.Delivery{Kind: place.Kind, Group: place.GroupResolution, Key: place.ResolutionKey{Source: 3, Version: 1}.String(), Attempt: 1}
	g := run.NewGroup(clk)
	g.Go("first", func(wait.Deadline) { svc.Resolution(wait.DeliveryProjection.Start(clk), d) })
	if err := geo.entered.Wait(wait.Shutdown.Start(clk)); err != nil {
		t.Fatalf("no request started: %v", err)
	}
	var second work.Outcome
	g2 := run.NewGroup(clk)
	g2.Go("second", func(wait.Deadline) { second = svc.Resolution(wait.Cleanup.Start(clk), d) })
	// The first waits for its release (one timer); the second waits for the
	// provider or for its pacer slot (another).
	clk.BlockUntil(2)
	clk.Advance(30 * time.Second)
	// The second has ended, by its deadline, before the first is let go.
	if _, err := g2.Wait(wait.Shutdown.Start(clk)); err != nil {
		t.Fatalf("join second: %v", err)
	}
	geo.release.Open()
	if _, err := g.Wait(wait.Shutdown.Start(clk)); err != nil {
		t.Fatalf("join: %v", err)
	}
	got := cell.Do(geo.state, func(f *flight) flight { return *f })
	if got.max != 1 || got.total != 1 {
		t.Errorf("%d requests, at most %d in flight; want the second to wait for the first", got.total, got.max)
	}
	if second == work.Done() {
		t.Errorf("the second delivery finished without the provider: %+v", second)
	}
}

// dbCatalog serves the settings and the resolution commit from a real catalog.
type dbCatalog struct {
	*fakeCatalog
	t *testing.T
	d *catalogtest.DB
}

func (c dbCatalog) Settings(wait.Deadline) (store.Settings, error) {
	return catalogtest.Read(c.t, c.d, store.Geocoding{}.Get())
}

func (c dbCatalog) CommitResolution(_ wait.Deadline, p store.PreparedResolution, v uint64) (store.CommitResult, error) {
	return catalogtest.Write(c.t, c.d, store.Resolution{}.Commit(owner.System(), p, v))
}

// A row that disabling geocoding left pending is not derived again after a
// stale delivery of it: the deriver's read and the staleness test are one
// predicate (amendment 440, DESIGN 7.3).
func TestStaleDeliveryIsNotDerivedAgain(t *testing.T) {
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, receiptstore.Schema, assetstore.Schema, store.Schema)
	d.SetNow(time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC))
	on := enabled(0).Geocoding
	r, err := catalogtest.Write(t, d, store.Geocoding{}.Set(owner.System(), on))
	if err != nil {
		t.Fatal(err)
	}
	read := func() *place.ResolutionRow {
		row, err := catalogtest.Read(t, d, store.Resolution{}.Row())
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	if row := read(); row == nil || int64(row.Source) != r.Settings.Revision {
		t.Fatalf("row after the request: %+v", row)
	}
	if _, err := catalogtest.Write(t, d, store.Geocoding{}.Set(owner.System(), place.DefaultGeocoding())); err != nil {
		t.Fatal(err)
	}
	clk := clock.NewFake(time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC))
	svc := ops.New(ops.Config{Catalog: dbCatalog{&fakeCatalog{}, t, d}, Clock: clk, IDs: &id.Sequence{}, Geocoder: &fakeGeocoder{}})
	stale := work.Delivery{Kind: place.Kind, Group: place.GroupResolution,
		Key: place.ResolutionKey{Source: r.Settings.Revision, Version: 1}.String(), Attempt: 1}
	if got := svc.Resolution(wait.DeliveryProjection.Start(clk), stale); got != work.Stale() {
		t.Fatalf("delivery at the old revision: %+v", got)
	}
	if row := read(); place.ResolutionOf(row) != place.ResolutionPending {
		t.Fatalf("the stale delivery moved the row: %+v", row)
	}
	for _, s := range svc.Sources() {
		plan, err := catalogtest.Read(t, d, s.Read(clk.Now()))
		if err != nil {
			t.Fatalf("%s: %v", s.Name, err)
		}
		if len(plan.Due) != 0 {
			t.Errorf("%s derives after the stale delivery: %+v", s.Name, plan.Due)
		}
	}
}
