package store_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/place"
	"lumilio.dev/server/internal/place/store"
)

// The cluster list: the biggest first, then the newest, then by id; the
// filters by Repository and geohash; the page and the total.
func TestListClusters(t *testing.T) {
	w := newWorld(t)
	w.photo(w.alice, "a1.jpg", tokyoLat, tokyoLon)
	w.photo(w.alice, "a2.jpg", tokyoLat, tokyoLon)
	w.photo(w.alice, "b.jpg", louvreLat, louvreLon)
	w.photo(w.bob, "c.jpg", eiffelLat, eiffelLon)
	w.project(w.alice)
	w.tick(time.Second)
	w.project(w.bob)
	all := owner.Everyone()
	page := view(w, clusters.List(all, store.ListQuery{Limit: 100}))
	if page.Total != 3 || len(page.Clusters) != 3 {
		t.Fatalf("%+v", page)
	}
	if page.Clusters[0].Geohash != "xn76ggr" || page.Clusters[0].PhotoCount != 2 || page.Clusters[1].Geohash != "u09tunq" {
		t.Errorf("order: %s(%d), %s", page.Clusters[0].Geohash, page.Clusters[0].PhotoCount, page.Clusters[1].Geohash)
	}
	p2 := view(w, clusters.List(all, store.ListQuery{Limit: 1, Offset: 1}))
	if p2.Total != 3 || len(p2.Clusters) != 1 || p2.Clusters[0].ID != page.Clusters[1].ID {
		t.Errorf("second page %+v", p2)
	}
	if end := view(w, clusters.List(all, store.ListQuery{Limit: 10, Offset: 5})); end.Total != 3 || end.Clusters == nil || len(end.Clusters) != 0 {
		t.Errorf("beyond the end: %+v", end)
	}
	if f := view(w, clusters.List(all, store.ListQuery{Limit: 10, Geohash: "xn76ggr"})); f.Total != 1 || f.Clusters[0].Geohash != "xn76ggr" {
		t.Errorf("geohash filter: %+v", f)
	}
	if f := view(w, clusters.List(all, store.ListQuery{Limit: 10, Geohash: " zzzzzzz "})); f.Total != 0 || len(f.Clusters) != 0 {
		t.Errorf("unknown geohash: %+v", f)
	}
	if f := view(w, clusters.List(all, store.ListQuery{Limit: 10, Repository: w.repo[w.bob].String()})); f.Total != 1 {
		t.Errorf("repository filter: %+v", f)
	}
	if f := view(w, clusters.List(all, store.ListQuery{Limit: 10, Repository: "   "})); f.Total != 3 {
		t.Errorf("a blank repository is no filter: %+v", f)
	}
	if f := view(w, clusters.List(owner.Of(w.alice), store.ListQuery{Limit: 10})); f.Total != 2 {
		t.Errorf("alice's: %+v", f)
	}
	c := page.Clusters[0]
	if c.Precision != 7 || c.Owner != int64(w.alice) || c.Repository != w.repo[w.alice].String() || c.Status != place.ClusterDisabled {
		t.Errorf("fields %+v", c)
	}
}

// Places: the port of the old service test (places_test.go): clusters of one
// name merge into one place, trashed assets do not count, the newest active
// asset is the cover, a name in two countries stays two places, an unresolved
// cluster is no place, the query matches name, region and country.
func TestPlacesGroupClustersAndPickTheNewestCover(t *testing.T) {
	w := newWorld(t)
	base := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	at := func(name string, lat, lon float64, taken time.Time) string {
		in := w.photo(w.alice, name, lat, lon)
		w.meta(in, lat, lon, taken)
		return in.Asset.String()
	}
	kOld := at("k1.jpg", 35.011, 135.768, base)
	kMid := at("k2.jpg", 35.011, 135.768, base.Add(24*time.Hour))
	kNew := at("k3.jpg", 35.0211, 135.778, base.Add(48*time.Hour))
	kTrashed := w.photo(w.alice, "k4.jpg", 35.0211, 135.778)
	w.meta(kTrashed, 35.0211, 135.778, base.Add(72*time.Hour))
	parisFR := at("p1.jpg", 48.856, 2.352, base.Add(10*time.Hour))
	parisUS := at("p2.jpg", 33.660, -95.555, base.Add(12*time.Hour))
	at("u1.jpg", 37.774, -122.419, base.Add(14*time.Hour))
	w.project(w.alice)
	w.trash(kTrashed)
	_ = kOld
	_ = kMid
	_ = kNew
	_ = parisFR
	_ = parisUS

	name := func(lat float64, city, region, country, status string) {
		w.exec(`UPDATE location_clusters SET city = ?2, region = ?3, country = ?4, label = ?5, geocode_status = ?6 WHERE abs(centroid_latitude - ?1) < 0.5`,
			lat, city, region, country, city+", "+country, status)
	}
	name(35, "Kyoto", "Kyoto Prefecture", "Japan", "resolved")
	name(48.856, "Paris", "Ile-de-France", "France", "resolved")
	name(33.66, "Paris", "Texas", "United States", "resolved")
	name(37.774, "", "", "", "pending")
	if n := w.count(`SELECT count(*) FROM location_clusters`); n < 5 {
		t.Fatalf("clusters: %d", n)
	}
	// Both Kyoto clusters merge: the geohashes of the two coordinates differ.
	kyoto := view(w, clusters.Places(owner.Everyone(), store.PlacesQuery{Limit: 50}))
	if kyoto.Total != 3 || len(kyoto.Places) != 3 {
		t.Fatalf("places %+v", kyoto)
	}
	first := kyoto.Places[0]
	if first.Name != "Kyoto" || first.AssetCount != 3 || first.CoverAsset == nil || *first.CoverAsset != kNew {
		t.Errorf("Kyoto: %+v cover %v", first, first.CoverAsset)
	}
	if first.Region == nil || *first.Region != "Kyoto Prefecture" || first.Country == nil || *first.Country != "Japan" || first.Key != place.EncodeKey("Kyoto", "Kyoto Prefecture", "Japan") {
		t.Errorf("Kyoto names: %+v", first)
	}
	if first.LatestTakenAt == nil || !first.LatestTakenAt.Equal(base.Add(48*time.Hour)) {
		t.Errorf("latest %v", first.LatestTakenAt)
	}
	if kyoto.Places[1].Key == kyoto.Places[2].Key {
		t.Error("the two Paris places share a key")
	}
	q := view(w, clusters.Places(owner.Everyone(), store.PlacesQuery{Limit: 50, Query: " FRANCE "}))
	if q.Total != 1 || q.Places[0].Name != "Paris" || *q.Places[0].Country != "France" {
		t.Errorf("query: %+v", q)
	}
	if q = view(w, clusters.Places(owner.Everyone(), store.PlacesQuery{Limit: 50, Query: "texas"})); q.Total != 1 {
		t.Errorf("region query: %+v", q)
	}
	if q = view(w, clusters.Places(owner.Everyone(), store.PlacesQuery{Limit: 1, Offset: 1})); q.Total != 3 || len(q.Places) != 1 {
		t.Errorf("page: %+v", q)
	}
	// Past the end the old statement counted per row: no row, total 0.
	if q = view(w, clusters.Places(owner.Everyone(), store.PlacesQuery{Limit: 10, Offset: 9})); q.Total != 0 || len(q.Places) != 0 || q.Places == nil {
		t.Errorf("past the end: %+v", q)
	}
	if q = view(w, clusters.Places(owner.Everyone(), store.PlacesQuery{Limit: 50, Repository: w.repo[w.bob].String()})); q.Total != 0 {
		t.Errorf("another Repository: %+v", q)
	}
	if q = view(w, clusters.Places(owner.Of(w.bob), store.PlacesQuery{Limit: 50})); q.Total != 0 {
		t.Errorf("another owner: %+v", q)
	}
	// A place whose region repeats its name leaves the region out.
	w.exec(`UPDATE location_clusters SET city = 'Kyoto', region = 'kyoto' WHERE abs(centroid_latitude - 35) < 0.5`)
	if q = view(w, clusters.Places(owner.Everyone(), store.PlacesQuery{Limit: 50, Query: "japan"})); q.Total != 1 || q.Places[0].Region != nil {
		t.Errorf("region equal to the name: %+v", q.Places)
	}
	// The statement sqlc compiled (its CTE's SELECT * written out) answers
	// what the hand-written one did, for every filter above.
	for _, qy := range []store.PlacesQuery{
		{Limit: 50}, {Limit: 50, Query: "japan"}, {Limit: 50, Query: "texas"}, {Limit: 1, Offset: 1}, {Limit: 10, Offset: 9},
		{Limit: 50, Repository: w.repo[w.alice].String()}, {Limit: 50, Repository: w.repo[w.bob].String()},
	} {
		for _, sc := range []owner.Scope{owner.Everyone(), owner.Of(w.alice), owner.Of(w.bob)} {
			got, want := view(w, clusters.Places(sc, qy)), view(w, oldPlaces(sc, qy))
			if fmt.Sprint(placeRows(got)) != fmt.Sprint(want) {
				t.Errorf("%+v %v: generated %v, old %v", qy, sc, placeRows(got), want)
			}
		}
	}
}

// oldPlacesSQL is the hand-written statement Clusters.Places ran before it
// moved to queries.sql (amendment 482), kept to run beside the generated one.
const oldPlacesSQL = `
WITH named_assets AS (
  SELECT
    a.asset_id,
    COALESCE(a.taken_time, a.upload_time) AS sort_time,
    lc.centroid_latitude,
    lc.centroid_longitude,
    COALESCE(NULLIF(TRIM(lc.city), ''), NULLIF(TRIM(lc.region), ''), NULLIF(TRIM(lc.country), ''), NULLIF(TRIM(lc.label), '')) AS place_name,
    COALESCE(NULLIF(TRIM(lc.region), ''), '') AS place_region,
    COALESCE(NULLIF(TRIM(lc.country), ''), '') AS place_country
  FROM location_clusters lc
  JOIN location_cluster_assets lca ON lca.cluster_id = lc.cluster_id
  JOIN assets a ON a.asset_id = lca.asset_id
  WHERE lc.geocode_status IN ('resolved', 'cached')
    AND a.lifecycle_state = 'active'
    AND (?1 IS NULL OR lc.repository_id = ?1)
    AND (?2 IS NULL OR lc.owner_id = ?2)
),
filtered AS (
  SELECT
    asset_id, sort_time, centroid_latitude, centroid_longitude, place_name, place_region, place_country,
    lower(place_name) AS name_key,
    lower(place_region) AS region_key,
    lower(place_country) AS country_key
  FROM named_assets
  WHERE place_name IS NOT NULL
    AND (
      ?3 IS NULL
      OR lower(place_name) LIKE ?3
      OR lower(place_region) LIKE ?3
      OR lower(place_country) LIKE ?3
    )
),
dedup_assets AS (
  SELECT
    asset_id,
    MAX(sort_time) AS sort_time,
    AVG(centroid_latitude) AS lat,
    AVG(centroid_longitude) AS lng,
    MIN(place_name) AS place_name,
    MIN(place_region) AS place_region,
    MIN(place_country) AS place_country,
    name_key, region_key, country_key
  FROM filtered
  GROUP BY asset_id, name_key, region_key, country_key
),
ranked AS (
  SELECT
    *,
    ROW_NUMBER() OVER (
      PARTITION BY name_key, region_key, country_key
      ORDER BY sort_time DESC, asset_id DESC
    ) AS rn
  FROM dedup_assets
),
agg AS (
  SELECT
    name_key, region_key, country_key,
    MIN(place_name) AS name,
    MIN(place_region) AS region,
    MIN(place_country) AS country,
    COUNT(*) AS asset_count,
    AVG(lat) AS centroid_latitude,
    AVG(lng) AS centroid_longitude,
    MAX(sort_time) AS latest_taken_at
  FROM dedup_assets
  GROUP BY name_key, region_key, country_key
)
SELECT
  CAST(agg.name AS TEXT) AS name,
  CAST(agg.region AS TEXT) AS region,
  CAST(agg.country AS TEXT) AS country,
  CAST(agg.asset_count AS INTEGER) AS asset_count,
  cover.asset_id AS cover_asset_id,
  CAST(agg.centroid_latitude AS REAL) AS centroid_latitude,
  CAST(agg.centroid_longitude AS REAL) AS centroid_longitude,
  agg.latest_taken_at,
  CAST(COUNT(*) OVER() AS INTEGER) AS total_count
FROM agg
LEFT JOIN ranked cover
  ON cover.name_key = agg.name_key
  AND cover.region_key = agg.region_key
  AND cover.country_key = agg.country_key
  AND cover.rn = 1
ORDER BY agg.asset_count DESC, agg.latest_taken_at DESC, agg.name ASC
LIMIT ?4 OFFSET ?5`

// placeRow is one row as both statements answer it.
type placeRow struct {
	name, region, country string
	count                 int64
	cover                 string
	lat, lng              float64
	latest                int64
	total                 int64
}

func placeRows(p store.PlacesPage) []placeRow {
	var out []placeRow
	for _, s := range p.Places {
		r := placeRow{name: s.Name, count: s.AssetCount, lat: s.Latitude, lng: s.Longitude, total: p.Total}
		r.region, r.country = deref(s.Region), deref(s.Country)
		r.cover = deref(s.CoverAsset)
		if s.LatestTakenAt != nil {
			r.latest = s.LatestTakenAt.UnixMicro()
		}
		out = append(out, r)
	}
	return out
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// oldPlaces runs oldPlacesSQL as Clusters.Places bound it, and maps its rows
// as Clusters.Places does (the summary's names through place.SummaryOf).
func oldPlaces(sc owner.Scope, qy store.PlacesQuery) db.Read[[]placeRow] {
	return func(q db.Query) ([]placeRow, error) {
		var arg, repo, pattern any
		if u, one := sc.User(); one {
			arg = int64(u)
		} else if !sc.IsEveryone() && !sc.IsSystem() {
			return nil, nil
		}
		if r := strings.TrimSpace(qy.Repository); r != "" {
			repo = r
		}
		if s := strings.ToLower(strings.TrimSpace(qy.Query)); s != "" {
			pattern = "%" + s + "%"
		}
		rows := q.Rows(oldPlacesSQL, repo, arg, pattern, int64(qy.Limit), int64(qy.Offset))
		defer func() { _ = rows.Close() }()
		var out []placeRow
		var total int64
		for rows.Next() {
			var (
				r      placeRow
				cover  *string
				latest db.Time
				n      int64
			)
			if err := rows.Scan(&r.name, &r.region, &r.country, &r.count, &cover, &r.lat, &r.lng, &latest, &n); err != nil {
				return nil, err
			}
			if total == 0 {
				total = n
			}
			_, region, country := place.SummaryOf(r.name, r.region, r.country)
			r.region, r.country, r.cover = deref(region), deref(country), deref(cover)
			if latest.Valid {
				r.latest = latest.UnixMicro()
			}
			out = append(out, r)
		}
		for i := range out {
			out[i].total = total
		}
		return out, rows.Err()
	}
}

// The planning read: located PHOTOs with a present file in the Repository,
// active, of the owner; nothing of another owner or Repository.
func TestSnapshot(t *testing.T) {
	w := newWorld(t)
	w.photo(w.alice, "a.jpg", tokyoLat, tokyoLon)
	w.plain(w.alice, "none.jpg")
	t2 := w.photo(w.alice, "t.jpg", louvreLat, louvreLon)
	w.trash(t2)
	w.photo(w.bob, "b.jpg", eiffelLat, eiffelLon)
	s := view(w, clusters.Snapshot(sys, w.repo[w.alice], w.alice))
	if len(s.Desired) != 1 || s.Desired[0].Geohash != "xn76ggr" || len(s.Stored) != 0 {
		t.Fatalf("%+v", s)
	}
	if s := view(w, clusters.Snapshot(sys, w.repo[w.bob], w.alice)); len(s.Desired) != 0 {
		t.Errorf("another Repository: %+v", s)
	}
	w.project(w.alice)
	s = view(w, clusters.Snapshot(sys, w.repo[w.alice], w.alice))
	if len(s.Stored) != 1 || len(s.Stored[0].Members) != 1 || s.Stored[0].PhotoCount != 1 {
		t.Errorf("stored %+v", s.Stored)
	}
}

// The members follow their Asset's purge and the FTS index follows the
// clusters (the followers location_search_fts_*).
func TestFollowersOfTheClusters(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, "a.jpg", tokyoLat, tokyoLon)
	w.photo(w.alice, "b.jpg", louvreLat, louvreLon)
	w.project(w.alice)
	w.exec(`UPDATE location_clusters SET label = 'Tokyo Tower, Japan', city = 'Tokyo' WHERE geohash = 'xn76ggr'`)
	hits := func(match string) int64 {
		return w.count(`SELECT count(*) FROM location_search_fts WHERE location_search_fts MATCH ?1`, match)
	}
	if hits("Tokyo") != 1 || hits("xn76ggr") != 1 || hits("Paris") != 0 {
		t.Errorf("fts: tokyo %d, geohash %d, paris %d", hits("Tokyo"), hits("xn76ggr"), hits("Paris"))
	}
	w.exec(`UPDATE location_clusters SET label = 'Eiffel', city = 'Paris' WHERE geohash = 'u09tvny'`)
	if hits("Paris") != 1 {
		t.Error("an update of a name did not reach the index")
	}
	w.purge(a)
	if n := w.count(`SELECT count(*) FROM location_cluster_assets`); n != 1 {
		t.Errorf("members after a purge: %d", n)
	}
	w.project(w.alice)
	if hits("Tokyo") != 0 || hits("xn76ggr") != 0 {
		t.Error("a deleted cluster stays in the index")
	}
}
