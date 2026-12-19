package ops_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/place"
	"lumilio.dev/server/internal/place/store"
	"lumilio.dev/server/internal/work"
)

func enabled(rev int64) store.Settings {
	return store.Settings{Revision: rev, Geocoding: place.Geocoding{Provider: place.ProviderNominatim, NominatimEndpoint: "https://geo.example.org/r", Language: "en", UserAgent: "ua"}}
}

func str(s string) *string { return &s }

func (e *env) resolve(rev int64, version uint64) work.Outcome {
	return e.deliver(e.svc.Resolution, place.GroupResolution, place.ResolutionKey{Source: rev, Version: version}.String())
}

func pend(n uint64, lat, lon float64, attempts int64) store.Pending {
	return store.Pending{Cluster: id.Nth(n), Geohash: fmt.Sprintf("gh%d", n), Latitude: lat, Longitude: lon, Attempts: attempts}
}

// only is the one batch a delivery committed.
func (e *env) only(t *testing.T) store.PreparedResolution {
	t.Helper()
	if len(e.cat.resolved) != 1 {
		t.Fatalf("%d commits", len(e.cat.resolved))
	}
	return e.cat.resolved[0]
}

// A revision that is not the current one, or geocoding disabled, is an empty
// complete batch: the commit decides (stale, or apply-disabled).
func TestResolutionNothingToAsk(t *testing.T) {
	for name, s := range map[string]store.Settings{
		"revision moved": enabled(9),
		"disabled":       {Revision: 3, Geocoding: place.DefaultGeocoding()},
	} {
		e := newEnv()
		e.cat.settings = []store.Settings{s}
		e.cat.pending = []store.Pending{pend(1, 1, 2, 0)}
		if got := e.resolve(3, 1); got != work.Done() {
			t.Errorf("%s: %+v", name, got)
		}
		p := e.only(t)
		if p.Revision != 3 || len(p.Items) != 0 || !p.Complete || len(e.geo.calls) != 0 {
			t.Errorf("%s: %+v calls %v", name, p, e.geo.calls)
		}
	}
}

func TestResolutionFromTheCacheAndTheProvider(t *testing.T) {
	e := newEnv()
	e.cat.settings = []store.Settings{enabled(3)}
	e.cat.pending = []store.Pending{pend(1, 10, 20, 0), pend(2, 30, 40, 0)}
	e.cat.cached["gh1"] = &store.CacheEntry{Label: str("Cached, Place"), City: str("Cached"), Country: str("Land")}
	e.geo.answers[point(30, 40)] = place.ReverseResult{Label: "Away, Place", City: "Away", Raw: []byte(`{"a":1}`)}
	got := e.resolve(3, 1)
	p := e.only(t)
	if len(p.Items) != 2 || p.Revision != 3 {
		t.Fatalf("%+v", p)
	}
	hit, ok := p.Items[0], p.Items[1]
	if hit.Event != place.ClusterOnCacheHit || hit.Cluster != id.Nth(1) || *hit.Label != "Cached, Place" || *hit.City != "Cached" || *hit.Country != "Land" || hit.Region != nil {
		t.Errorf("cache hit %+v", hit)
	}
	if hit.SourceKey != enabled(3).Geocoding.SourceKey() || hit.Provider != "nominatim" || hit.Language != "en" {
		t.Errorf("source of the cache hit %+v", hit)
	}
	if ok.Event != place.ClusterOnProviderOk || *ok.Label != "Away, Place" || *ok.City != "Away" || ok.Country != nil || string(ok.Raw) != `{"a":1}` || ok.Geohash != "gh2" || ok.Latitude != 30 {
		t.Errorf("provider ok %+v", ok)
	}
	if len(e.geo.calls) != 1 || e.geo.calls[0] != point(30, 40) {
		t.Errorf("the cache did not answer: %v", e.geo.calls)
	}
	if !p.Complete || got != work.Done() {
		t.Errorf("complete %v, outcome %+v", p.Complete, got)
	}
}

// A provider that asks to wait: the delay is the Retry-After, and a retry is
// work left, so the batch is not complete; the schedule had no backoff yet
// (the commit writes it), so the delivery asks again after a second.
func TestResolutionRetryAfter(t *testing.T) {
	e := newEnv()
	e.cat.settings = []store.Settings{enabled(3)}
	e.cat.pending = []store.Pending{pend(3, 50, 60, 2)}
	e.geo.errs[point(50, 60)] = &place.ProviderError{Retryable: true, RetryAfter: 40 * time.Second, StatusCode: 429, Cause: errors.New("busy")}
	now := e.clk.Now()
	got := e.resolve(3, 1)
	p := e.only(t)
	retry := p.Items[0]
	if retry.Event != place.ClusterOnProviderRetryable || retry.Attempts != 3 || !retry.Next.Equal(now.Add(40*time.Second)) {
		t.Errorf("retry %+v", retry)
	}
	if p.Complete || got != work.More(place.MinNextDelay) {
		t.Errorf("complete %v, outcome %+v", p.Complete, got)
	}
}

func TestResolutionProviderFailureClasses(t *testing.T) {
	for _, c := range []struct {
		name     string
		err      error
		attempts int64
		event    place.ClusterEvent
		attempt  int64
		complete bool
	}{
		{"retryable", &place.ProviderError{Retryable: true, Cause: errors.New("x")}, 0, place.ClusterOnProviderRetryable, 1, false},
		{"not retryable", &place.ProviderError{Cause: errors.New("x")}, 0, place.ClusterOnProviderFatal, 1, true},
		{"a plain error is retryable", errors.New("reset"), 2, place.ClusterOnProviderRetryable, 3, false},
		{"the seventh try still retries", &place.ProviderError{Retryable: true}, 6, place.ClusterOnProviderRetryable, 7, false},
		{"the eighth try is the last", &place.ProviderError{Retryable: true}, 7, place.ClusterOnProviderFatal, 8, true},
	} {
		e := newEnv()
		e.cat.settings = []store.Settings{enabled(3)}
		e.cat.pending = []store.Pending{pend(1, 10, 20, c.attempts)}
		e.geo.errs[point(10, 20)] = c.err
		e.resolve(3, 1)
		it := e.only(t).Items[0]
		if it.Event != c.event || it.Attempts != c.attempt || e.only(t).Complete != c.complete {
			t.Errorf("%s: %+v complete %v", c.name, it, e.only(t).Complete)
		}
		if c.event == place.ClusterOnProviderFatal && !it.Next.IsZero() {
			t.Errorf("%s: a failed cluster has a next attempt", c.name)
		}
	}
}

func TestResolutionScheduleAndSnooze(t *testing.T) {
	// More than 25 pending: the batch takes 25 and asks again at once.
	e := newEnv()
	e.cat.settings = []store.Settings{enabled(3)}
	for i := uint64(1); i <= 26; i++ {
		e.cat.pending = append(e.cat.pending, pend(i, float64(i), float64(i), 0))
		e.cat.cached[fmt.Sprintf("gh%d", i)] = &store.CacheEntry{Label: str("x")}
	}
	e.cat.schedule = store.Schedule{Pending: 26}
	got := e.resolve(3, 1)
	if p := e.only(t); len(p.Items) != place.MaxClustersPerRun || p.Complete || p.NextDelay != time.Second || got != work.More(time.Second) {
		t.Errorf("%d items, complete %v, delay %v, outcome %+v", len(p.Items), p.Complete, p.NextDelay, got)
	}
	// Clusters waiting for their backoff: the snooze is until the earliest.
	e = newEnv()
	e.cat.settings = []store.Settings{enabled(3)}
	e.cat.schedule = store.Schedule{Pending: 2, Next: e.clk.Now().Add(90 * time.Second)}
	if got = e.resolve(3, 1); got != work.More(90*time.Second) || e.only(t).Complete {
		t.Errorf("waiting: %+v", got)
	}
	// A backoff that is already over is still at least a second.
	e = newEnv()
	e.cat.settings = []store.Settings{enabled(3)}
	e.cat.schedule = store.Schedule{Pending: 1, Next: e.clk.Now().Add(-time.Minute)}
	if got = e.resolve(3, 1); got != work.More(time.Second) {
		t.Errorf("overdue: %+v", got)
	}
	// Everything handled and nothing waiting: done.
	e = newEnv()
	e.cat.settings = []store.Settings{enabled(3)}
	e.cat.pending = []store.Pending{pend(1, 1, 1, 0)}
	e.cat.cached["gh1"] = &store.CacheEntry{Label: str("x")}
	e.cat.schedule = store.Schedule{Pending: 1}
	if got = e.resolve(3, 1); got != work.Done() || !e.only(t).Complete {
		t.Errorf("handled: %+v", got)
	}
}

func TestResolutionCommitOutcomesAndFailures(t *testing.T) {
	boom := errors.New("boom")
	for _, c := range []struct {
		name string
		res  func(store.PreparedResolution, uint64) (store.CommitResult, error)
		want work.Outcome
	}{
		{"applied", func(store.PreparedResolution, uint64) (store.CommitResult, error) {
			return store.CommitResult{Outcome: place.CommitApplied}, nil
		}, work.Done()},
		{"stale", func(store.PreparedResolution, uint64) (store.CommitResult, error) {
			return store.CommitResult{Outcome: place.CommitStale}, nil
		}, work.Stale()},
		{"duplicate", func(store.PreparedResolution, uint64) (store.CommitResult, error) {
			return store.CommitResult{Outcome: place.CommitDuplicate}, nil
		}, work.Stale()},
		{"conflict", func(store.PreparedResolution, uint64) (store.CommitResult, error) {
			return store.CommitResult{}, fmt.Errorf("%w: x", place.ErrStale)
		}, work.Stale()},
		{"failure", func(store.PreparedResolution, uint64) (store.CommitResult, error) { return store.CommitResult{}, boom }, work.Retry(boom)},
	} {
		e := newEnv()
		e.cat.settings = []store.Settings{enabled(3)}
		e.cat.commitRes = c.res
		if got := e.resolve(3, 7); got != c.want || e.cat.versions[0] != 7 {
			t.Errorf("%s: %+v, version %v", c.name, got, e.cat.versions)
		}
	}
	// A catalog that cannot be read is retried; a revision that moves between
	// two clusters of a batch is stale and commits nothing.
	e := newEnv()
	e.cat.settingErr = boom
	if got := e.resolve(3, 1); got != work.Retry(boom) || len(e.cat.resolved) != 0 {
		t.Errorf("unreadable: %+v", got)
	}
	e = newEnv()
	e.cat.settings = []store.Settings{enabled(3), enabled(3), enabled(4)}
	e.cat.pending = []store.Pending{pend(1, 1, 1, 0), pend(2, 2, 2, 0)}
	e.cat.cached["gh1"], e.cat.cached["gh2"] = &store.CacheEntry{Label: str("x")}, &store.CacheEntry{Label: str("y")}
	if got := e.resolve(3, 1); got != work.Stale() || len(e.cat.resolved) != 0 {
		t.Errorf("moved under the batch: %+v commits %d", got, len(e.cat.resolved))
	}
	for _, bad := range []string{"", "x", "all:0:1", "all:3:0", "all:3", "one:3:1"} {
		e = newEnv()
		if got := e.deliver(e.svc.Resolution, place.GroupResolution, bad); ended(got) {
			t.Errorf("%q ended normally: %+v", bad, got)
		}
	}
}
