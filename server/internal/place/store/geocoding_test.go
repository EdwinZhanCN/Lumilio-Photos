package store_test

import (
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/place"
	"lumilio.dev/server/internal/place/store"
)

func TestGeocodingDefaultsAndRoundTrip(t *testing.T) {
	w := newWorld(t)
	got := view(w, geocoding.Get())
	if got.Revision != 1 || got.Geocoding != place.DefaultGeocoding() {
		t.Fatalf("defaults: %+v", got)
	}
	// The same aggregate: nothing is written, the revision stays.
	if r := unchanged(w, "same", geocoding.Set(sys, place.DefaultGeocoding())); r.Changed || r.Settings.Revision != 1 {
		t.Errorf("same aggregate: %+v", r)
	}
	// A candidate that normalizes to the stored aggregate is the same one.
	d := place.DefaultGeocoding()
	d.Language = " EN "
	if r := unchanged(w, "same after normalizing", geocoding.Set(sys, d)); r.Changed {
		t.Errorf("%+v", r)
	}
	// A change moves the revision and is read back normalized.
	g := place.Geocoding{Provider: " Nominatim ", NominatimEndpoint: "HTTPS://Geo.Example.org/reverse", Language: "FR", UserAgent: " Me "}
	r := must(w, geocoding.Set(sys, g))
	if !r.Changed || r.Settings.Revision != 2 || r.Settings.Geocoding.Provider != "nominatim" || r.Settings.Geocoding.NominatimEndpoint != "https://geo.example.org/reverse" {
		t.Fatalf("set: %+v", r)
	}
	if got = view(w, geocoding.Get()); got != r.Settings {
		t.Errorf("read back %+v, want %+v", got, r.Settings)
	}
	// Enabling requested the resolution at the new revision.
	if row := view(w, resolution.Row()); row == nil || row.Source != 2 || row.Version != 1 {
		t.Errorf("resolution %+v", row)
	}
	// A refusal wraps ErrInvalid and writes nothing, whatever it names.
	for name, bad := range map[string]place.Geocoding{
		"provider": {Provider: "x", NominatimEndpoint: g.NominatimEndpoint, Language: "en", UserAgent: "a"},
		"endpoint": {Provider: "nominatim", NominatimEndpoint: "ftp://x", Language: "en", UserAgent: "a"},
		"language": {Provider: "nominatim", NominatimEndpoint: g.NominatimEndpoint, Language: "", UserAgent: "a"},
		"agent":    {Provider: "nominatim", NominatimEndpoint: g.NominatimEndpoint, Language: "en", UserAgent: "a\nb"},
	} {
		refuses(w, name, geocoding.Set(sys, bad), is(place.ErrInvalid))
	}
}

// setClusters puts one cluster of each state in a scope: the cells of
// geocoding-disabled, source-changed and user-agent-changed.
func (w *world) clustersOfEveryState() map[place.ClusterState]string {
	w.t.Helper()
	out := map[place.ClusterState]string{}
	for i, st := range []place.ClusterState{place.ClusterPending, place.ClusterDisabled, place.ClusterCached, place.ClusterResolved, place.ClusterFailed} {
		cid := w.newID().String()
		out[st] = cid
		w.exec(`INSERT INTO location_clusters (cluster_id, owner_id, repository_id, geohash, centroid_latitude, centroid_longitude, photo_count, label, city, provider,
				geocode_status, geocoded_at, geocode_attempt_count, geocode_next_attempt_at, created_at, updated_at)
			VALUES (?1, ?2, ?3, ?4, 1, 2, 1, 'Somewhere', 'There', 'nominatim', ?5, 5, 3, 7, 1, 1)`,
			cid, int64(w.alice), w.repo[w.alice].String(), "gh"+string(rune('a'+i)), string(st))
	}
	return out
}

type snap struct {
	status  place.ClusterState
	label   *string
	prov    *string
	attempt int64
	next    int64
}

func (w *world) snap(cid string) snap {
	w.t.Helper()
	c := w.cluster(cid)
	return snap{status: c.Status, label: c.Label, prov: c.Provider,
		attempt: w.count(`SELECT geocode_attempt_count FROM location_clusters WHERE cluster_id = ?1`, cid),
		next:    w.count(`SELECT coalesce(geocode_next_attempt_at, 0) FROM location_clusters WHERE cluster_id = ?1`, cid)}
}

// geocoding-disabled, source-changed and user-agent-changed, every state:
// the cells of location-cluster-geocode, through the settings update.
func TestGeocodingChangeMovesEveryCluster(t *testing.T) {
	enabled := place.Geocoding{Provider: "nominatim", NominatimEndpoint: "https://geo.example.org/reverse", Language: "en", UserAgent: "A"}

	t.Run("geocoding-disabled", func(t *testing.T) {
		w := newWorld(t)
		must(w, geocoding.Set(sys, enabled))
		w.exec(`DELETE FROM location_resolution_pipeline_state`)
		ids := w.clustersOfEveryState()
		must(w, geocoding.Set(sys, place.DefaultGeocoding()))
		for st, cid := range ids {
			s := w.snap(cid)
			if st == place.ClusterPending || st == place.ClusterFailed {
				if s.status != place.ClusterDisabled || s.prov == nil || *s.prov != "disabled" || s.attempt != 0 || s.next != 0 || s.label == nil {
					t.Errorf("%v: %+v", st, s)
				}
			} else {
				if s.status != st || s.attempt != 3 || s.next != 7 {
					t.Errorf("%v: %+v", st, s)
				}
			}
		}
		if view(w, resolution.Row()) != nil {
			t.Error("disabling requested a resolution")
		}
	})

	t.Run("source-changed", func(t *testing.T) {
		for name, next := range map[string]place.Geocoding{
			"endpoint": {Provider: "nominatim", NominatimEndpoint: "https://other.example.org/reverse", Language: "en", UserAgent: "A"},
			"language": {Provider: "nominatim", NominatimEndpoint: enabled.NominatimEndpoint, Language: "fr", UserAgent: "A"},
		} {
			w := newWorld(t)
			must(w, geocoding.Set(sys, enabled))
			ids := w.clustersOfEveryState()
			must(w, geocoding.Set(sys, next))
			for st, cid := range ids {
				if s := w.snap(cid); s.status != place.ClusterPending || s.label != nil || s.prov != nil || s.attempt != 0 || s.next != 0 {
					t.Errorf("%s: %v: %+v", name, st, s)
				}
			}
			if row := view(w, resolution.Row()); row == nil || row.Source != 3 || row.Version != 2 {
				t.Errorf("%s: resolution %+v", name, row)
			}
		}
		// disabled -> enabled is a new source too.
		w := newWorld(t)
		ids := w.clustersOfEveryState()
		must(w, geocoding.Set(sys, enabled))
		for st, cid := range ids {
			if s := w.snap(cid); s.status != place.ClusterPending || s.label != nil {
				t.Errorf("enable: %v: %+v", st, s)
			}
		}
	})

	t.Run("user-agent-changed", func(t *testing.T) {
		w := newWorld(t)
		must(w, geocoding.Set(sys, enabled))
		ids := w.clustersOfEveryState()
		next := enabled
		next.UserAgent = "B"
		must(w, geocoding.Set(sys, next))
		for st, cid := range ids {
			s := w.snap(cid)
			if st == place.ClusterPending || st == place.ClusterDisabled || st == place.ClusterFailed {
				if s.status != place.ClusterPending || s.attempt != 0 || s.next != 0 || s.label == nil {
					t.Errorf("%v: %+v", st, s)
				}
			} else {
				if s.status != st || s.attempt != 3 || s.next != 7 {
					t.Errorf("%v: %+v", st, s)
				}
			}
		}
		if row := view(w, resolution.Row()); row == nil || row.Source != 3 {
			t.Errorf("resolution %+v", row)
		}
	})
}

// The settings update moves the clusters of the scope it is given: bob's
// scope leaves alice's clusters alone (INV-07).
func TestGeocodingChangeIsScoped(t *testing.T) {
	w := newWorld(t)
	ids := w.clustersOfEveryState()
	g := place.DefaultGeocoding()
	g.Provider = place.ProviderNominatim
	must(w, geocoding.Set(owner.Of(w.bob), g))
	if s := w.snap(ids[place.ClusterResolved]); s.status != place.ClusterResolved || s.label == nil {
		t.Errorf("bob's settings update moved alice's cluster: %+v", s)
	}
	// The invalid scope sees none and still stores the aggregate.
	g.Language = "de"
	must(w, geocoding.Set(owner.Scope{}, g))
	if s := w.snap(ids[place.ClusterResolved]); s.status != place.ClusterResolved {
		t.Errorf("the invalid scope moved a cluster: %+v", s)
	}
	if got := view(w, geocoding.Get()); got.Geocoding.Language != "de" {
		t.Errorf("%+v", got)
	}
}

func TestCacheGet(t *testing.T) {
	w := newWorld(t)
	w.exec(`INSERT INTO reverse_geocode_cache (source_key, geohash, provider, language, latitude, longitude, label, queried_at, expires_at)
		VALUES ('k', 'g1', 'nominatim', 'en', 1, 2, 'A place', 100, ?1), ('k', 'g2', 'nominatim', 'en', 1, 2, 'Forever', 100, NULL)`, w.now.Add(time.Hour).UnixMicro())
	for _, c := range []struct {
		name                      string
		key, hash, provider, lang string
		at                        time.Time
		want                      string
	}{
		{"live", "k", "g1", "nominatim", "en", w.now, "A place"},
		{"no expiry", "k", "g2", "nominatim", "en", w.now.Add(1000 * time.Hour), "Forever"},
		{"expired", "k", "g1", "nominatim", "en", w.now.Add(2 * time.Hour), ""},
		{"source", "other", "g1", "nominatim", "en", w.now, ""},
		{"provider", "k", "g1", "disabled", "en", w.now, ""},
		{"language", "k", "g1", "nominatim", "fr", w.now, ""},
		{"geohash", "k", "g9", "nominatim", "en", w.now, ""},
	} {
		got := view(w, cache.Get(c.key, c.hash, c.provider, c.lang, c.at))
		switch {
		case c.want == "" && got != nil:
			t.Errorf("%s: %+v", c.name, got)
		case c.want != "" && (got == nil || *got.Label != c.want):
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	// A second answer under the same key replaces the first (upsert).
	w, ids := pendingWorld(t)
	row := view(w, resolution.Row())
	item := clusterID(w, ids["xn76ggr"])
	item.Event, item.Provider, item.SourceKey, item.Language, item.Geohash = place.ClusterOnProviderOk, "nominatim", "k", "en", "xn76ggr"
	item.Label = str("First")
	must(w, resolution.Commit(sys, store.PreparedResolution{Revision: int64(row.Source), Items: []store.Resolved{item}}, row.Version))
	w.exec(`UPDATE location_clusters SET geocode_status = 'pending'`)
	item.Label = str("Second")
	must(w, resolution.Commit(sys, store.PreparedResolution{Revision: int64(row.Source), Items: []store.Resolved{item}}, row.Version))
	if n := w.count(`SELECT count(*) FROM reverse_geocode_cache`); n != 1 {
		t.Errorf("cache rows %d", n)
	}
	if got := view(w, cache.Get("k", "xn76ggr", "nominatim", "en", w.now)); got == nil || *got.Label != "Second" {
		t.Errorf("%+v", got)
	}
}
