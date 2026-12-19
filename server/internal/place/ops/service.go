// Package ops is the operations of the place unit: the deliveries of the two
// projections it owns (the groups location and location_resolution of
// rebuild_projection_batch, DESIGN 7.4 "Routing"), their deriver sources, the
// rebuild request, the reads of the two lists, and the provider client behind
// the geocoder interface. Every transaction body is a function of
// place/store; this package decides when, on which lane and for how long.
package ops

import (
	"errors"
	"log/slog"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/place"
	"lumilio.dev/server/internal/place/store"
	"lumilio.dev/server/internal/work"
	"lumilio.dev/server/internal/work/states"
)

// Geocoder is the reverse geocoding provider: one point to its names. A
// failure is a *place.ProviderError (any other error is a retryable one).
type Geocoder interface {
	Reverse(dl wait.Deadline, g place.Geocoding, latitude, longitude float64) (place.ReverseResult, error)
}

// Catalog is what the operations ask of the catalog: one method for each read
// and each write of place/store that a delivery or a request makes. Its
// production form (NewCatalog) puts each on its lane and under its budget;
// a test gives the operations a fake, so what is tested is the operations'
// own decisions (outcomes, delays, classification of provider failures) and
// the transaction bodies are tested in place/store.
type Catalog interface {
	// Prepare plans one turn of a location scope at its derived revision.
	Prepare(dl wait.Deadline, key place.LocationKey, newID func() id.ID) (store.Prepared, error)
	// CommitLocation applies a prepared turn (background lane).
	CommitLocation(dl wait.Deadline, p store.Prepared, version uint64) (store.CommitResult, error)
	// Settings reads the geocoding aggregate and its revision.
	Settings(dl wait.Deadline) (store.Settings, error)
	// Pending lists the pending clusters whose backoff has passed.
	Pending(dl wait.Deadline, now time.Time, limit int) ([]store.Pending, error)
	// Cached reads a live cache entry, nil for none.
	Cached(dl wait.Deadline, sourceKey, geohash, provider, language string, now time.Time) (*store.CacheEntry, error)
	// Schedule reads the pending clusters' count and next attempt.
	Schedule(dl wait.Deadline) (store.Schedule, error)
	// CommitResolution applies a prepared batch (background lane).
	CommitResolution(dl wait.Deadline, p store.PreparedResolution, version uint64) (store.CommitResult, error)
	// Rebuild requests a rebuild (foreground lane).
	Rebuild(dl wait.Deadline, sc owner.Scope, repository string) (store.Rebuilt, error)
}

// NewCatalog is the Catalog over the generation's catalog: reads on the
// reader, a request on the foreground writer, a delivery's commit on the
// background writer (DESIGN 6.1, amendment 413).
func NewCatalog(reader *catalog.Reader, foreground, background *catalog.Writer) Catalog {
	return liveCatalog{reader: reader, fg: foreground, bg: background}
}

type liveCatalog struct {
	reader *catalog.Reader
	fg, bg *catalog.Writer
}

func (c liveCatalog) Prepare(dl wait.Deadline, k place.LocationKey, newID func() id.ID) (store.Prepared, error) {
	// The projection of a scope belongs to no request: the pipeline's scope.
	return catalog.View(c.reader, dl.Within(wait.ReadSnapshot), projection.Prepare(owner.System(), k.Repository, k.Owner, k.Source, newID))
}

func (c liveCatalog) CommitLocation(dl wait.Deadline, p store.Prepared, version uint64) (store.CommitResult, error) {
	return catalog.Transact(c.bg, dl.Within(wait.WriteBackground), projection.Commit(owner.System(), p, version))
}

func (c liveCatalog) Settings(dl wait.Deadline) (store.Settings, error) {
	return catalog.View(c.reader, dl.Within(wait.ReadSnapshot), geocoding.Get())
}

func (c liveCatalog) Pending(dl wait.Deadline, now time.Time, limit int) ([]store.Pending, error) {
	return catalog.View(c.reader, dl.Within(wait.ReadSnapshot), clusters.Pending(owner.System(), now, limit))
}

func (c liveCatalog) Cached(dl wait.Deadline, sourceKey, geohash, provider, language string, now time.Time) (*store.CacheEntry, error) {
	return catalog.View(c.reader, dl.Within(wait.ReadSnapshot), cacheStore.Get(sourceKey, geohash, provider, language, now))
}

func (c liveCatalog) Schedule(dl wait.Deadline) (store.Schedule, error) {
	return catalog.View(c.reader, dl.Within(wait.ReadSnapshot), clusters.Schedule(owner.System()))
}

func (c liveCatalog) CommitResolution(dl wait.Deadline, p store.PreparedResolution, version uint64) (store.CommitResult, error) {
	return catalog.Transact(c.bg, dl.Within(wait.WriteBackground), resolution.Commit(owner.System(), p, version))
}

func (c liveCatalog) Rebuild(dl wait.Deadline, sc owner.Scope, repository string) (store.Rebuilt, error) {
	return catalog.Transact(c.fg, dl, projection.RequestRebuild(sc, repository))
}

// Config is what New needs.
type Config struct {
	Catalog  Catalog
	Clock    clock.Clock
	IDs      id.Source
	Geocoder Geocoder
	Log      *slog.Logger
}

// Service is the place unit's operations.
type Service struct {
	cfg  Config
	pace *pacer
	log  *slog.Logger
}

// New returns the service. A nil Geocoder is the nominatim client.
func New(cfg Config) *Service {
	if cfg.Geocoder == nil {
		cfg.Geocoder = NewNominatim(cfg.Clock)
	}
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Service{cfg: cfg, pace: newPacer(), log: log}
}

var (
	projection = store.Projection{}
	resolution = store.Resolution{}
	clusters   = store.Clusters{}
	geocoding  = store.Geocoding{}
	cacheStore = store.Cache{}
)

// Registrations are the two routes the place unit serves, each with the
// budget of a projection (DESIGN 7.4).
func (s *Service) Registrations() []work.Registration {
	return []work.Registration{
		{Kind: place.Kind, Group: place.GroupLocation, Budget: wait.DeliveryProjection, Handler: s.Location},
		{Kind: place.Kind, Group: place.GroupResolution, Budget: wait.DeliveryProjection, Handler: s.Resolution},
	}
}

// Sources are the deriver's two reads: the scopes whose projection is behind
// its source, and the resolution when it is behind its version (DESIGN 7.3).
func (s *Service) Sources() []work.Source {
	return []work.Source{
		{Name: "location-projection", Read: func(time.Time) db.Read[states.Plan] { return projection.Derive(owner.System(), place.DeriveBatch) }},
		{Name: "location-resolution", Read: func(time.Time) db.Read[states.Plan] { return resolution.Derive() }},
	}
}

// RequestRebuild is POST /api/v1/locations/rebuild: a pending rebuild receipt
// and the scopes of the owners the scope sees moved on (store.RequestRebuild).
// repository is the text the caller named, "" for all.
func (s *Service) RequestRebuild(dl wait.Deadline, sc owner.Scope, repository string) (store.Rebuilt, error) {
	return s.cfg.Catalog.Rebuild(dl, sc, repository)
}

// ListClusters reads one page of clusters on the request's reader.
func (s *Service) ListClusters(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, q store.ListQuery) (store.ClusterPage, error) {
	return catalog.View(r, dl, clusters.List(sc, q))
}

// ListPlaces reads one page of named places and the geocoding setting on the
// request's reader. A limit outside 1..500 is 100 and a negative offset 0
// (place.PlacesPage).
func (s *Service) ListPlaces(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, q store.PlacesQuery) (store.PlacesResult, error) {
	q.Limit, q.Offset = place.PlacesPage(q.Limit, q.Offset)
	return catalog.View(r, dl, clusters.PlacesWithSettings(sc, q))
}

// outcomeOf maps an error of a delivery step: a stale plan or commit is a
// delivery nobody wants any more, anything else is retried.
func outcomeOf(err error) work.Outcome {
	if errors.Is(err, place.ErrStale) {
		return work.Stale()
	}
	return work.Retry(err)
}
