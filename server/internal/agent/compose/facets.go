package compose

import (
	"fmt"
	"strconv"
	"time"

	agentstore "lumilio.dev/server/internal/agent/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// The top-N of each named facet (legacy: facets.go:16-23).
const (
	topPlaces  = 5
	topPeople  = 5
	topCameras = 3
	topGear    = 5
	// yearGranularityThreshold switches multi-month histograms to year
	// buckets when the snapshot spans more than this many years.
	yearGranularityThreshold = 3
)

// FacetCount is one row of a named facet: a name (a bucket, a type, a place,
// a person, a camera, a focal length, a lens or a rating) and its count.
type FacetCount struct {
	Name  string
	Count int64
}

// Facet is the rows of one block; OK is false when the block failed, and the
// facet is then left out, as the old `if ...; err == nil` did.
type Facet struct {
	Rows []FacetCount
	OK   bool
}

// QualityRow is the block AgentFacetQualityStats.
type QualityRow struct {
	Scored             int64
	P25, P50, P75, P90 float64
	OK                 bool
}

// FacetRead is what the ten blocks answered for a set.
type FacetRead struct {
	Total, Liked int64
	// From and To are the first and last capture instants; Dated is false
	// when the set has none.
	From, To      time.Time
	Dated         bool
	OffsetMinutes int64
	Granularity   string
	Histogram     Facet
	Types         Facet
	Places        Facet
	People        Facet
	Cameras       Facet
	FocalLengths  Facet
	Lenses        Facet
	Ratings       Facet
	Quality       QualityRow
}

// Facets is the old BuildFacets: the set authorized as a whole, then the ten
// blocks AgentFacetOverview ... AgentFacetQualityStats (agent_facet_00..09.sql)
// in facets.go:28-150's order. The overview's error fails the read; each other
// block's error leaves its facet out. The histogram's granularity is chosen
// from the overview's range between the two reads (facets.go:41-53).
func Facets(sc owner.Scope, ids []id.ID) db.Read[FacetRead] {
	return func(q db.Query) (FacetRead, error) {
		if _, err := (agentstore.Membership{}).Authorized(sc, ids)(q); err != nil {
			return FacetRead{}, err
		}
		var f FacetRead
		if len(ids) == 0 {
			return f, nil
		}
		set := db.IDsParam(ids)
		var from, to db.Time
		// sqlc:unsupported json_each the set is a json_each table of the ids
		err := q.Row(`SELECT
    COUNT(*) AS total,
    MIN(COALESCE(a.taken_time, a.upload_time)) AS date_from,
    MAX(COALESCE(a.taken_time, a.upload_time)) AS date_to,
    COUNT(*) FILTER (WHERE a.liked = true) AS liked_count,
    COALESCE(MIN(a.capture_offset_minutes), 0) AS capture_offset_minutes
FROM assets a
WHERE a.asset_id IN (SELECT value FROM json_each(?1))
  AND a.lifecycle_state = 'active'`, set).Scan(&f.Total, &from, &to, &f.Liked, &f.OffsetMinutes)
		if err != nil {
			return FacetRead{}, fmt.Errorf("facet overview: %w", err)
		}
		f.Granularity = "month"
		if from.Valid && to.Valid && !from.IsZero() && !to.IsZero() {
			f.From, f.To, f.Dated = from.Time, to.Time, true
			f.Granularity = granularity(f.From, f.To)
		}
		// sqlc:unsupported json_each the set is a json_each table of the ids
		f.Histogram = counts(q.Rows(`WITH filter_params AS (
  SELECT CAST(?1 AS TEXT) AS asset_ids_json
)
SELECT
    strftime(
        CASE
            WHEN ?2 = 'hour' THEN '%Y-%m-%d %H:00'
            WHEN ?2 = 'day' THEN '%Y-%m-%d'
            WHEN ?2 = 'year' THEN '%Y'
            ELSE '%Y-%m'
        END,
        COALESCE(a.taken_time, a.upload_time) / 1000000,
        'unixepoch'
    ) AS bucket,
    COUNT(*) AS count
FROM assets a
WHERE a.asset_id IN (SELECT value FROM json_each((SELECT asset_ids_json FROM filter_params)))
  AND a.lifecycle_state = 'active'
GROUP BY 1
ORDER BY 1`, set, f.Granularity))
		// sqlc:unsupported json_each the set is a json_each table of the ids
		f.Types = counts(q.Rows(`SELECT a.type, COUNT(*) AS count
FROM assets a
WHERE a.asset_id IN (SELECT value FROM json_each(?1))
  AND a.lifecycle_state = 'active'
GROUP BY a.type`, set))
		// sqlc:unsupported json_each the set is a json_each table of the ids
		f.Places = counts(q.Rows(`WITH filter_params AS (
  SELECT CAST(?1 AS TEXT) AS asset_ids_json
)
SELECT
    COALESCE(lc.label, lc.city, lc.region, lc.country) AS name,
    COUNT(DISTINCT lca.asset_id) AS count
FROM location_cluster_assets lca
JOIN location_clusters lc ON lc.cluster_id = lca.cluster_id
WHERE lca.asset_id IN (SELECT value FROM json_each((SELECT asset_ids_json FROM filter_params)))
  AND COALESCE(lc.label, lc.city, lc.region, lc.country) IS NOT NULL
GROUP BY 1
ORDER BY count DESC
LIMIT ?2`, set, topPlaces))
		// sqlc:unsupported json_each the set is a json_each table of the ids
		f.People = counts(q.Rows(`WITH filter_params AS (
  SELECT CAST(?1 AS TEXT) AS asset_ids_json
)
SELECT
    fc.cluster_name AS name,
    COUNT(DISTINCT fi.asset_id) AS count
FROM face_items fi
JOIN face_cluster_members fcm ON fcm.face_id = fi.id
JOIN face_clusters fc ON fc.cluster_id = fcm.cluster_id
WHERE fi.asset_id IN (SELECT value FROM json_each((SELECT asset_ids_json FROM filter_params)))
  AND fc.cluster_name IS NOT NULL
  AND fc.cluster_name <> ''
GROUP BY 1
ORDER BY count DESC
LIMIT ?2`, set, topPeople))
		// sqlc:unsupported json_each the set is a json_each table of the ids
		f.Cameras = counts(q.Rows(`WITH filter_params AS (
  SELECT CAST(?1 AS TEXT) AS asset_ids_json
)
SELECT
    json_extract(a.specific_metadata, char(36) || '.camera_model') AS name,
    COUNT(*) AS count
FROM assets a
WHERE a.asset_id IN (SELECT value FROM json_each((SELECT asset_ids_json FROM filter_params)))
  AND a.lifecycle_state = 'active'
  AND json_extract(a.specific_metadata, char(36) || '.camera_model') IS NOT NULL
  AND json_extract(a.specific_metadata, char(36) || '.camera_model') <> ''
GROUP BY 1
ORDER BY count DESC
LIMIT ?2`, set, topCameras))
		// sqlc:unsupported json_each the set is a json_each table of the ids
		f.FocalLengths = counts(q.Rows(`WITH filter_params AS (
  SELECT CAST(?1 AS TEXT) AS asset_ids_json
)
SELECT t.name AS name, t.count AS count FROM (
    SELECT
        (round(json_extract(a.specific_metadata, char(36) || '.focal_length')) || 'mm') AS name,
        COUNT(*) AS count
    FROM assets a
    WHERE a.asset_id IN (SELECT value FROM json_each((SELECT asset_ids_json FROM filter_params)))
      AND a.lifecycle_state = 'active'
      AND json_type(a.specific_metadata, char(36) || '.focal_length') IN ('integer', 'real')
    GROUP BY 1
) t
WHERE t.name <> '0mm'
ORDER BY t.count DESC
LIMIT ?2`, set, topGear))
		// sqlc:unsupported json_each the set is a json_each table of the ids
		f.Lenses = counts(q.Rows(`WITH filter_params AS (
  SELECT CAST(?1 AS TEXT) AS asset_ids_json
)
SELECT
    json_extract(a.specific_metadata, char(36) || '.lens_model') AS name,
    COUNT(*) AS count
FROM assets a
WHERE a.asset_id IN (SELECT value FROM json_each((SELECT asset_ids_json FROM filter_params)))
  AND a.lifecycle_state = 'active'
  AND json_extract(a.specific_metadata, char(36) || '.lens_model') IS NOT NULL
  AND json_extract(a.specific_metadata, char(36) || '.lens_model') <> ''
GROUP BY 1
ORDER BY count DESC
LIMIT ?2`, set, topGear))
		// sqlc:unsupported json_each the set is a json_each table of the ids
		f.Ratings = ratingCounts(q.Rows(`SELECT COALESCE(a.rating, 0) AS rating, COUNT(*) AS count
FROM assets a
WHERE a.asset_id IN (SELECT value FROM json_each(?1))
  AND a.lifecycle_state = 'active'
GROUP BY 1
ORDER BY 1`, set))
		var qr QualityRow
		// sqlc:unsupported json_each the set is a json_each table of the ids
		if err := q.Row(`WITH ranked AS (
    SELECT
        score,
        ROW_NUMBER() OVER (ORDER BY score) AS rank_number,
        COUNT(*) OVER () AS total
    FROM asset_quality_scores
    WHERE asset_id IN (SELECT value FROM json_each(?1))
)
SELECT
    COUNT(*) AS scored_count,
    COALESCE(MIN(CASE WHEN rank_number >= (total + 3) / 4 THEN score END), 0) AS p25,
    COALESCE(MIN(CASE WHEN rank_number >= (total + 1) / 2 THEN score END), 0) AS p50,
    COALESCE(MIN(CASE WHEN rank_number >= (3 * total + 3) / 4 THEN score END), 0) AS p75,
    COALESCE(MIN(CASE WHEN rank_number >= (9 * total + 9) / 10 THEN score END), 0) AS p90
FROM ranked`, set).Scan(&qr.Scored, &qr.P25, &qr.P50, &qr.P75, &qr.P90); err == nil {
			qr.OK = true
		}
		f.Quality = qr
		return f, nil
	}
}

// counts reads a (name, count) result; a failed block is a facet not OK. A
// name that is not text is the empty name (the old sqliteString).
func counts(rows db.Rows) Facet {
	out := Facet{Rows: []FacetCount{}}
	err := each(rows, func() error {
		var name any
		var n int64
		if err := rows.Scan(&name, &n); err != nil {
			return err
		}
		out.Rows = append(out.Rows, FacetCount{Name: textOf(name), Count: n})
		return nil
	})
	out.OK = err == nil
	return out
}

func textOf(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []byte:
		return string(t)
	}
	return ""
}

// ratingCounts reads the (rating, count) result of AgentFacetRatingDist; the
// rating is its decimal text.
func ratingCounts(rows db.Rows) Facet {
	out := Facet{Rows: []FacetCount{}}
	err := each(rows, func() error {
		var r, n int64
		if err := rows.Scan(&r, &n); err != nil {
			return err
		}
		out.Rows = append(out.Rows, FacetCount{Name: strconv.FormatInt(r, 10), Count: n})
		return nil
	})
	out.OK = err == nil
	return out
}

// granularity is chooseHistogramGranularity (facets.go:217-231): one day is
// hour buckets, one month day buckets, a span over three years year buckets,
// else month buckets.
func granularity(from, to time.Time) string {
	fy, fm, fd := from.Date()
	ty, tm, td := to.Date()
	switch {
	case fy == ty && fm == tm && fd == td:
		return "hour"
	case fy == ty && fm == tm:
		return "day"
	case to.Sub(from) > yearGranularityThreshold*365*24*time.Hour:
		return "year"
	}
	return "month"
}
