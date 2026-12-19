package ops

import (
	"errors"
	"time"

	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/place"
	"lumilio.dev/server/internal/place/store"
	"lumilio.dev/server/internal/work"
)

// pacer keeps two provider requests at least ProviderMinInterval apart, across
// every delivery of the process (legacy: requestPacer, a mutex held for the
// request; here the next free start is claimed in a cell and waited for
// outside it, so a cell stays a leaf).
//
// The pacer also holds the single permit of the provider: at most one provider
// request is in flight in the process (legacy: requestPacer.acquire, released
// around the HTTP call, places/service.go:1093-1110, 1162-1168).
type pacer struct {
	next   *cell.Cell[time.Time]
	permit *wait.Queue[struct{}]
}

func newPacer() *pacer {
	p := &pacer{next: cell.New(time.Time{}), permit: wait.NewQueue[struct{}](1)}
	p.permit.TryPut(struct{}{})
	return p
}

// slot claims the next start at or after now.
func (p *pacer) slot(now time.Time) time.Time {
	return cell.Do(p.next, func(next *time.Time) time.Time {
		at, after := place.NextSlot(now, *next)
		*next = after
		return at
	})
}

// pause waits until the next free provider start, within dl.
func (s *Service) pause(dl wait.Deadline) error {
	at := s.pace.slot(s.cfg.Clock.Now())
	if !at.After(s.cfg.Clock.Now()) {
		return nil
	}
	var idle wait.Signal
	if err := idle.Waiter().Wait(dl.Until(at)); err != nil && s.cfg.Clock.Now().Before(at) {
		return err
	}
	return nil
}

// withProvider runs one provider request: the permit is held from before the
// start slot is claimed until f, the call of Geocoder.Reverse, has returned, so
// two deliveries never have two requests in flight. It answers the deadline
// ending before the request could start, in which case f did not run.
func (s *Service) withProvider(dl wait.Deadline, f func()) error {
	if _, err := s.pace.permit.Take(dl); err != nil {
		return err
	}
	defer s.pace.permit.TryPut(struct{}{})
	if err := s.pause(dl); err != nil {
		return err
	}
	f()
	return nil
}

// Resolution is the handler of the group location_resolution (machines
// location-resolution-pipeline and location-cluster-geocode; legacy:
// PrepareLocationResolution, pipelineRuntime.prepareProjection kind
// location_resolution): it names up to 25 pending clusters from the cache or
// the provider, commits the outcomes in one transaction and, while clusters
// are left, asks to run again when the earliest of them is eligible, never
// sooner than a second. A revision of the geocoding settings that moved on
// is stale.
func (s *Service) Resolution(dl wait.Deadline, d work.Delivery) work.Outcome {
	key, err := place.ParseResolutionKey(d.Key)
	if err != nil {
		return work.Cancel(err)
	}
	prepared, err := s.prepareResolution(dl, key)
	if err != nil {
		return outcomeOf(err)
	}
	res, err := s.cfg.Catalog.CommitResolution(dl, prepared, key.Version)
	if err != nil {
		return outcomeOf(err)
	}
	if !prepared.Complete {
		return work.More(prepared.NextDelay)
	}
	if res.Outcome == place.CommitApplied {
		return work.Done()
	}
	return work.Stale()
}

// prepareResolution is the read and provider half of a batch: it changes
// nothing in the catalog, so it can be repeated after a crash (provider
// answers are immutable and the commit is fenced by the revision).
func (s *Service) prepareResolution(dl wait.Deadline, key place.ResolutionKey) (store.PreparedResolution, error) {
	cat := s.cfg.Catalog
	cur, err := cat.Settings(dl)
	if err != nil {
		return store.PreparedResolution{}, err
	}
	prepared := store.PreparedResolution{Revision: key.Source, Complete: true}
	if cur.Revision != key.Source || !cur.Geocoding.IsEnabled() {
		return prepared, nil
	}
	now := s.cfg.Clock.Now()
	pending, err := cat.Pending(dl, now, place.MaxClustersPerRun+1)
	if err != nil {
		return store.PreparedResolution{}, err
	}
	more := len(pending) > place.MaxClustersPerRun
	if more {
		pending = pending[:place.MaxClustersPerRun]
	}
	g := cur.Geocoding
	sourceKey := g.SourceKey()
	for _, c := range pending {
		// Every cluster is asked for at the revision the batch was derived for.
		if cur, err := cat.Settings(dl); err != nil {
			return store.PreparedResolution{}, err
		} else if cur.Revision != key.Source {
			return store.PreparedResolution{}, errStaleRevision
		}
		item := store.Resolved{Cluster: c.Cluster, Geohash: c.Geohash, Latitude: c.Latitude, Longitude: c.Longitude,
			SourceKey: sourceKey, Provider: g.Provider, Language: g.Language}
		hit, err := cat.Cached(dl, sourceKey, c.Geohash, g.Provider, g.Language, s.cfg.Clock.Now())
		if err != nil {
			return store.PreparedResolution{}, err
		}
		if hit != nil {
			item.Event = place.ClusterOnCacheHit
			item.Label, item.Country, item.Region, item.City = hit.Label, hit.Country, hit.Region, hit.City
			prepared.Items = append(prepared.Items, item)
			continue
		}
		var got place.ReverseResult
		var rerr error
		if err := s.withProvider(dl, func() { got, rerr = s.cfg.Geocoder.Reverse(dl, g, c.Latitude, c.Longitude) }); err != nil {
			return store.PreparedResolution{}, err
		}
		if rerr != nil {
			if dl.Err() != nil {
				return store.PreparedResolution{}, dl.Err()
			}
			var pe *place.ProviderError
			if !errors.As(rerr, &pe) {
				pe = &place.ProviderError{Retryable: true, Cause: rerr}
			}
			attempt := c.Attempts + 1
			item.Attempts = attempt
			item.Event, item.Next = place.ProviderFailure(attempt, pe, s.cfg.Clock.Now())
			prepared.Items = append(prepared.Items, item)
			continue
		}
		item.Event = place.ClusterOnProviderOk
		item.Label, item.Country, item.Region, item.City = nilIfEmpty(got.Label), nilIfEmpty(got.Country), nilIfEmpty(got.Region), nilIfEmpty(got.City)
		item.Raw = append([]byte(nil), got.Raw...)
		prepared.Items = append(prepared.Items, item)
	}
	sched, err := cat.Schedule(dl)
	if err != nil {
		return store.PreparedResolution{}, err
	}
	remaining := more || sched.Pending > int64(len(prepared.Items))
	for _, it := range prepared.Items {
		if it.Event == place.ClusterOnProviderRetryable {
			remaining = true
		}
	}
	prepared.Complete = !remaining
	if remaining {
		prepared.NextDelay = place.MinNextDelay
		if !sched.Next.IsZero() {
			prepared.NextDelay = max(sched.Next.Sub(s.cfg.Clock.Now()), place.MinNextDelay)
		}
	}
	return prepared, nil
}

// errStaleRevision is the geocoding revision moving on under a batch.
var errStaleRevision = errors.Join(place.ErrStale, errors.New("the geocoding revision moved on"))

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
