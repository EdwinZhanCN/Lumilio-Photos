package ops_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/place"
	"lumilio.dev/server/internal/place/ops"
	"lumilio.dev/server/internal/place/store"
	"lumilio.dev/server/internal/work"
	"lumilio.dev/server/internal/work/states"
)

// fakeCatalog scripts what the operations read and records what they write:
// the transaction bodies are place/store's and are tested there.
type fakeCatalog struct {
	prepare    func(place.LocationKey) (store.Prepared, error)
	commitLoc  func(store.Prepared, uint64) (store.CommitResult, error)
	settings   []store.Settings // consumed in order, the last one repeats
	settingErr error
	pending    []store.Pending
	cached     map[string]*store.CacheEntry
	schedule   store.Schedule
	commitRes  func(store.PreparedResolution, uint64) (store.CommitResult, error)

	prepared  []place.LocationKey
	committed []store.Prepared
	versions  []uint64
	resolved  []store.PreparedResolution
	settingN  int
}

func (f *fakeCatalog) Prepare(_ wait.Deadline, k place.LocationKey, newID func() id.ID) (store.Prepared, error) {
	f.prepared = append(f.prepared, k)
	if newID == nil || newID().IsZero() {
		return store.Prepared{}, errors.New("no identifiers")
	}
	return f.prepare(k)
}

func (f *fakeCatalog) CommitLocation(_ wait.Deadline, p store.Prepared, v uint64) (store.CommitResult, error) {
	f.committed, f.versions = append(f.committed, p), append(f.versions, v)
	return f.commitLoc(p, v)
}

func (f *fakeCatalog) Settings(wait.Deadline) (store.Settings, error) {
	if f.settingErr != nil {
		return store.Settings{}, f.settingErr
	}
	i := min(f.settingN, len(f.settings)-1)
	f.settingN++
	return f.settings[i], nil
}

func (f *fakeCatalog) Pending(_ wait.Deadline, _ time.Time, limit int) ([]store.Pending, error) {
	if limit != place.MaxClustersPerRun+1 {
		return nil, fmt.Errorf("limit %d", limit)
	}
	return f.pending, nil
}

func (f *fakeCatalog) Cached(_ wait.Deadline, _, geohash, _, _ string, _ time.Time) (*store.CacheEntry, error) {
	return f.cached[geohash], nil
}

func (f *fakeCatalog) Schedule(wait.Deadline) (store.Schedule, error) { return f.schedule, nil }

func (f *fakeCatalog) CommitResolution(_ wait.Deadline, p store.PreparedResolution, v uint64) (store.CommitResult, error) {
	f.resolved, f.versions = append(f.resolved, p), append(f.versions, v)
	if f.commitRes == nil {
		return store.CommitResult{Outcome: place.CommitApplied}, nil
	}
	return f.commitRes(p, v)
}

func (f *fakeCatalog) Rebuild(_ wait.Deadline, sc owner.Scope, repo string) (store.Rebuilt, error) {
	if repo == "boom" {
		return store.Rebuilt{}, errors.New("boom")
	}
	return store.Rebuilt{Receipt: id.Nth(7), Scopes: 2}, nil
}

// fakeGeocoder answers from a table of points and records its calls.
type fakeGeocoder struct {
	answers map[string]place.ReverseResult
	errs    map[string]error
	calls   []string
}

func point(lat, lon float64) string { return fmt.Sprintf("%.4f,%.4f", lat, lon) }

func (f *fakeGeocoder) Reverse(_ wait.Deadline, g place.Geocoding, lat, lon float64) (place.ReverseResult, error) {
	k := point(lat, lon)
	f.calls = append(f.calls, k)
	if err := f.errs[k]; err != nil {
		return place.ReverseResult{}, err
	}
	if r, ok := f.answers[k]; ok {
		return r, nil
	}
	return place.ReverseResult{}, &place.ProviderError{Cause: fmt.Errorf("no answer for %s", k)}
}

type env struct {
	clk *clock.Fake
	cat *fakeCatalog
	geo *fakeGeocoder
	svc *ops.Service
}

func newEnv() *env {
	clk := clock.NewFake(time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC))
	e := &env{clk: clk, cat: &fakeCatalog{cached: map[string]*store.CacheEntry{}}, geo: &fakeGeocoder{answers: map[string]place.ReverseResult{}, errs: map[string]error{}}}
	e.svc = ops.New(ops.Config{Catalog: e.cat, Clock: clk, IDs: &id.Sequence{}, Geocoder: e.geo})
	return e
}

func (e *env) deliver(h work.Handler, group, key string) work.Outcome {
	return h(wait.DeliveryProjection.Start(e.clk), work.Delivery{Kind: place.Kind, Group: group, Key: key, Attempt: 1})
}

var scope = place.LocationKey{Repository: id.Nth(2001), Owner: 5, Source: 4}

func ended(o work.Outcome) bool { return o == work.Done() || o == work.Stale() }

func TestLocationOutcomes(t *testing.T) {
	boom := errors.New("boom")
	complete := store.Prepared{Source: 4, Turn: place.Turn{Complete: true, Mutations: []place.Mutation{{Cluster: id.Nth(1)}}}}
	cut := store.Prepared{Source: 4, Turn: place.Turn{Complete: false}}
	for _, c := range []struct {
		name    string
		prepare func(place.LocationKey) (store.Prepared, error)
		commit  func(store.Prepared, uint64) (store.CommitResult, error)
		want    work.Outcome
		commits int
	}{
		{"complete and applied", func(place.LocationKey) (store.Prepared, error) { return complete, nil },
			func(store.Prepared, uint64) (store.CommitResult, error) {
				return store.CommitResult{Outcome: place.CommitApplied}, nil
			}, work.Done(), 1},
		{"complete and stale", func(place.LocationKey) (store.Prepared, error) { return complete, nil },
			func(store.Prepared, uint64) (store.CommitResult, error) {
				return store.CommitResult{Outcome: place.CommitStale}, nil
			}, work.Stale(), 1},
		{"complete and a duplicate", func(place.LocationKey) (store.Prepared, error) { return complete, nil },
			func(store.Prepared, uint64) (store.CommitResult, error) {
				return store.CommitResult{Outcome: place.CommitDuplicate}, nil
			}, work.Stale(), 1},
		{"cut turn runs again after the continuation", func(place.LocationKey) (store.Prepared, error) { return cut, nil },
			func(store.Prepared, uint64) (store.CommitResult, error) {
				return store.CommitResult{Outcome: place.CommitApplied}, nil
			}, work.More(0), 1},
		{"cut turn that went stale still runs again", func(place.LocationKey) (store.Prepared, error) { return cut, nil },
			func(store.Prepared, uint64) (store.CommitResult, error) {
				return store.CommitResult{Outcome: place.CommitStale}, nil
			}, work.More(0), 1},
		{"nothing to do", func(place.LocationKey) (store.Prepared, error) { return store.Prepared{Noop: true}, nil }, nil, work.Stale(), 0},
		{"planned at an old revision", func(place.LocationKey) (store.Prepared, error) {
			return store.Prepared{}, fmt.Errorf("%w: moved", place.ErrStale)
		}, nil, work.Stale(), 0},
		{"plan fails", func(place.LocationKey) (store.Prepared, error) { return store.Prepared{}, boom }, nil, work.Retry(boom), 0},
		{"commit conflicts", func(place.LocationKey) (store.Prepared, error) { return complete, nil },
			func(store.Prepared, uint64) (store.CommitResult, error) {
				return store.CommitResult{}, fmt.Errorf("%w: conflict", place.ErrStale)
			}, work.Stale(), 1},
		{"commit fails", func(place.LocationKey) (store.Prepared, error) { return complete, nil },
			func(store.Prepared, uint64) (store.CommitResult, error) { return store.CommitResult{}, boom }, work.Retry(boom), 1},
	} {
		e := newEnv()
		e.cat.prepare, e.cat.commitLoc = c.prepare, c.commit
		got := e.deliver(e.svc.Location, place.GroupLocation, scope.String())
		if got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
		if len(e.cat.committed) != c.commits {
			t.Errorf("%s: %d commits", c.name, len(e.cat.committed))
		}
		if len(e.cat.prepared) != 1 || e.cat.prepared[0] != scope {
			t.Errorf("%s: prepared %+v", c.name, e.cat.prepared)
		}
		if c.commits == 1 && e.cat.versions[0] != uint64(scope.Source) {
			t.Errorf("%s: the commit carries version %d", c.name, e.cat.versions[0])
		}
	}
	e := newEnv()
	for _, bad := range []string{"", "nonsense", "a:b:c", scope.Repository.String() + ":0:4", scope.Repository.String() + ":5:0", scope.Repository.String() + ":5"} {
		if got := e.deliver(e.svc.Location, place.GroupLocation, bad); ended(got) {
			t.Errorf("%q ended normally: %+v", bad, got)
		}
	}
	if len(e.cat.prepared) != 0 {
		t.Error("a malformed delivery read the catalog")
	}
}

func TestRegistrationsAndSources(t *testing.T) {
	e := newEnv()
	regs := e.svc.Registrations()
	if len(regs) != 2 {
		t.Fatalf("%d registrations", len(regs))
	}
	seen := map[string]bool{}
	for _, r := range regs {
		if r.Kind != "rebuild_projection_batch" || r.Budget != wait.DeliveryProjection || r.Handler == nil || !states.KnownRoute(r.Kind, r.Group) {
			t.Errorf("registration %+v", r)
		}
		seen[r.Group] = true
	}
	if !seen["location"] || !seen["location_resolution"] {
		t.Errorf("groups %v", seen)
	}
	srcs := e.svc.Sources()
	if len(srcs) != 2 || srcs[0].Name == srcs[1].Name || srcs[0].Read == nil || srcs[1].Read == nil {
		t.Errorf("sources %+v", srcs)
	}
}

func TestRequestRebuildIsTheCatalogsRequest(t *testing.T) {
	e := newEnv()
	r, err := e.svc.RequestRebuild(wait.WriteForeground.Start(e.clk), owner.Everyone(), "")
	if err != nil || r.Scopes != 2 || r.Receipt != id.Nth(7) {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := e.svc.RequestRebuild(wait.WriteForeground.Start(e.clk), owner.Everyone(), "boom"); err == nil {
		t.Error("an error of the catalog was lost")
	}
}
