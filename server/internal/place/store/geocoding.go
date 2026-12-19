package store

import (
	"fmt"
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/place"
)

// Geocoding is the only writer of place_geocoding: the aggregate of the old
// settings columns geocoding_* (amendment 408). It has no machine; the PATCH
// of the settings reaches it through SetGeocoding, whose composition also
// moves the clusters and requests the resolution (followers.tsv,
// `system/settings.go:443-480`).
type Geocoding struct{}

// Settings is the aggregate and the revision it is at.
type Settings struct {
	Geocoding place.Geocoding
	Revision  int64
}

// Get reads the aggregate: the defaults at revision 1 while no row exists.
func (Geocoding) Get() db.Read[Settings] {
	return func(q db.Query) (Settings, error) { return loadGeocoding(q) }
}

func loadGeocoding(q db.Query) (Settings, error) {
	r, err := geocodingRow(q)
	if noRows(err) {
		return Settings{Geocoding: place.DefaultGeocoding(), Revision: 1}, nil
	}
	if err != nil {
		return Settings{}, fmt.Errorf("read geocoding settings: %w", err)
	}
	s := Settings{Revision: r.Revision}
	s.Geocoding.Provider, s.Geocoding.NominatimEndpoint, s.Geocoding.Language, s.Geocoding.UserAgent = r.Provider, r.NominatimEndpoint, r.Language, r.UserAgent
	// The row holds a normalized aggregate; normalizing again is the old read
	// (normalizeStoredGeocoding) and cannot fail for a row this store wrote.
	n, err := s.Geocoding.Normalize()
	if err != nil {
		return Settings{}, fmt.Errorf("normalize stored geocoding settings: %w", err)
	}
	s.Geocoding = n
	return s, nil
}

// write is the upsert of the aggregate at a revision.
func (Geocoding) write(tx db.Tx, g place.Geocoding, revision int64) error {
	err := writeGeocoding(tx, writeGeocodingParams{
		Provider: g.Provider, NominatimEndpoint: g.NominatimEndpoint, Language: g.Language, UserAgent: g.UserAgent,
		Revision: revision, UpdatedAt: db.TimeOf(tx.Now()),
	})
	if err != nil {
		return fmt.Errorf("write geocoding settings: %w", err)
	}
	return nil
}

// SetResult is what SetGeocoding did.
type SetResult struct {
	Settings Settings
	// Changed says the aggregate differed from the stored one: the revision
	// moved on, the clusters were reset and, when enabled, a resolution was requested.
	Changed bool
}

// SetGeocoding is the geocoding PATCH of the settings, inside the caller's
// transaction: the candidate is normalized (a refusal wraps place.ErrInvalid
// and writes nothing); when it differs from the stored aggregate the revision
// moves on and the row is written, and then, as the old update did, disabling
// geocoding disables the clusters that are pending or failed, a new source
// resets every cluster to pending, a new user agent alone returns the
// disabled and failed ones to pending, and an enabled aggregate requests the
// resolution at the new revision. The scope is the clusters' (the
// administrator's Everyone).
func SetGeocoding(sc owner.Scope, tx db.Tx, candidate place.Geocoding) (SetResult, error) {
	next, err := candidate.Normalize()
	if err != nil {
		return SetResult{}, err
	}
	cur, err := loadGeocoding(tx)
	if err != nil {
		return SetResult{}, err
	}
	if next == cur.Geocoding {
		return SetResult{Settings: cur}, nil
	}
	rev := cur.Revision + 1
	if err := (Geocoding{}).write(tx, next, rev); err != nil {
		return SetResult{}, err
	}
	switch {
	case !next.IsEnabled() && cur.Geocoding.IsEnabled():
		err = (Clusters{}).applyGeocodingChange(sc, tx, place.ClusterOnGeocodingDisabled)
	case next.IsEnabled() && cur.Geocoding.SourceKey() != next.SourceKey():
		err = (Clusters{}).applyGeocodingChange(sc, tx, place.ClusterOnSourceChanged)
	case next.IsEnabled() && cur.Geocoding.UserAgent != next.UserAgent:
		err = (Clusters{}).applyGeocodingChange(sc, tx, place.ClusterOnUserAgentChanged)
	}
	if err != nil {
		return SetResult{}, err
	}
	if next.IsEnabled() {
		if err := (Resolution{}).Request(tx, uint64(rev)); err != nil {
			return SetResult{}, err
		}
	}
	return SetResult{Settings: Settings{Geocoding: next, Revision: rev}, Changed: true}, nil
}

// Set is SetGeocoding as one write.
func (Geocoding) Set(sc owner.Scope, candidate place.Geocoding) db.Write[SetResult] {
	return func(tx db.Tx) (SetResult, error) { return SetGeocoding(sc, tx, candidate) }
}

// Cache is the only writer of reverse_geocode_cache.
type Cache struct{}

// CacheEntry is one cached provider answer.
type CacheEntry struct {
	SourceKey, Geohash, Provider, Language string
	Latitude, Longitude                    float64
	Label, Country, Region, City           *string
	Raw                                    []byte
	QueriedAt, ExpiresAt                   time.Time
}

// Get reads the live entry of a source and geohash for a provider and
// language: one that has not expired at now (legacy: GetReverseGeocodeCache).
func (Cache) Get(sourceKey, geohash, provider, language string, now time.Time) db.Read[*CacheEntry] {
	return func(q db.Query) (*CacheEntry, error) {
		r, err := cacheEntryRow(q, cacheEntryRowParams{SourceKey: sourceKey, Geohash: geohash, Provider: provider, Language: language, ExpiresAt: db.TimeOf(now)})
		if noRows(err) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("get reverse geocode cache: %w", err)
		}
		e := CacheEntry{
			SourceKey: r.SourceKey, Geohash: r.Geohash, Provider: r.Provider, Language: r.Language, Latitude: r.Latitude, Longitude: r.Longitude,
			Label: r.Label, Country: r.Country, Region: r.Region, City: r.City, QueriedAt: r.QueriedAt.Time, ExpiresAt: r.ExpiresAt.Time,
		}
		if r.RawResponse != nil {
			e.Raw = []byte(r.RawResponse)
		}
		return &e, nil
	}
}

// upsert stores one provider answer under (source key, geohash), replacing
// the earlier one (legacy: UpsertReverseGeocodeCache).
func (Cache) upsert(tx db.Tx, e CacheEntry) error {
	var raw db.JSON
	if len(e.Raw) > 0 {
		raw = db.JSON(e.Raw)
	}
	err := upsertCacheEntry(tx, upsertCacheEntryParams{
		SourceKey: e.SourceKey, Geohash: e.Geohash, Provider: e.Provider, Language: e.Language, Latitude: e.Latitude, Longitude: e.Longitude,
		Label: e.Label, Country: e.Country, Region: e.Region, City: e.City, RawResponse: raw,
		QueriedAt: db.TimeOf(e.QueriedAt), ExpiresAt: db.TimeOf(e.ExpiresAt),
	})
	if err != nil {
		return fmt.Errorf("cache reverse geocode result: %w", err)
	}
	return nil
}
