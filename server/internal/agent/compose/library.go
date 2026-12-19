package compose

import (
	"fmt"
	"time"

	"lumilio.dev/server/internal/agent"
	agentstore "lumilio.dev/server/internal/agent/store"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// The blocks of the old agent library that read a JSON array of identifiers
// through json_each stay hand-written here under `sqlc:unsupported json_each`
// (amendments 484, 498); each keeps the old statement's text with its
// sqlc.arg names numbered. The blocks sqlc compiles are in queries.sql.

func parseID(s string) (id.ID, error) {
	v, err := id.Parse(s)
	if err != nil {
		return id.ID{}, fmt.Errorf("agent compose: bad identifier %q: %w", s, err)
	}
	return v, nil
}

// each runs rows to the end, calling scan on each; it closes rows.
func each(rows db.Rows, scan func() error) error {
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := scan(); err != nil {
			return err
		}
	}
	return rows.Err()
}

// idRows reads a one-column result of asset ids.
func idRows(rows db.Rows) ([]id.ID, error) {
	out := []id.ID{}
	var s string
	err := each(rows, func() error {
		if err := rows.Scan(&s); err != nil {
			return err
		}
		v, err := parseID(s)
		if err != nil {
			return err
		}
		out = append(out, v)
		return nil
	})
	return out, err
}

// mediaItemsCTE is the old view media_item_browse_facts (migration
// 000001:1596) as a CTE, as browse/store's factsCTE writes it.
func mediaItemsCTE() string {
	return `media_item_browse_facts AS (
  SELECT
    mi.media_item_id, mi.owner_id, mi.repository_id, mi.media_kind, mi.primary_asset_id,
    COUNT(mia.asset_id) AS component_count,
    MAX(CASE WHEN mia.relation = 'raw_original' THEN 1 ELSE 0 END) AS has_raw,
    MAX(CASE WHEN mia.relation = 'jpeg_original' THEN 1 ELSE 0 END) AS has_jpeg,
    MAX(CASE WHEN mia.relation = 'edited_version' THEN 1 ELSE 0 END) AS has_edited,
    MAX(CASE WHEN mia.relation = 'live_photo_video' THEN 1 ELSE 0 END) AS has_live_motion,
    asm.stack_id, asm.position AS stack_position, s.stack_kind,
    ` + assetstore.Listable("mi.primary_asset_id") + ` AS listable
  FROM media_items mi
  JOIN media_item_assets mia ON mia.media_item_id = mi.media_item_id
  LEFT JOIN asset_stack_members asm ON asm.media_item_id = mi.media_item_id
  LEFT JOIN asset_stacks s ON s.stack_id = asm.stack_id
  GROUP BY mi.media_item_id, mi.owner_id, mi.repository_id, mi.media_kind, mi.primary_asset_id, asm.stack_id, asm.position, s.stack_kind
)`
}

// mediaItemRefs is the block GetMediaItemRefsUnified
// (catalog/repo/queries/assets_01.sql:1) with the conditions the agent's
// filter can set. The conditions the agent never set (an asset id scope, a
// query, asset types, a repository, a folder, one tag, a person and a
// lifecycle other than active) were NULL in every old call and are left out.
func mediaItemRefs(q db.Query, user owner.UserID, f AssetFilter) ([]id.ID, error) {
	var from, to any
	if f.DateFrom != nil {
		from = db.TimeOf(*f.DateFrom)
	}
	if f.DateTo != nil {
		to = db.TimeOf(*f.DateTo)
	}
	opt := func(s string) any {
		if s == "" {
			return nil
		}
		return s
	}
	var filenameOperator any
	if f.FilenameContains != nil {
		filenameOperator = "contains"
	}
	text := `WITH filter_params AS (
  SELECT
    CAST(?1 AS TEXT) AS tag_names_json,
    CAST(?2 AS TEXT) AS stack_kinds_json
), ` + mediaItemsCTE() + `
SELECT facts.media_item_id, facts.primary_asset_id
FROM media_item_browse_facts facts
JOIN assets pa ON pa.asset_id = facts.primary_asset_id
WHERE pa.lifecycle_state = 'active'
  AND (facts.listable = 1 OR pa.lifecycle_state <> 'active')
  AND (?3 IS NULL OR pa.type = ?3)
  AND facts.owner_id = ?4
  AND (
    (SELECT tag_names_json FROM filter_params) IS NULL
    OR (
      SELECT COUNT(DISTINCT t2.tag_name)
      FROM asset_tags at2
      JOIN tags t2 ON t2.tag_id = at2.tag_id
      WHERE at2.asset_id = pa.asset_id
        AND t2.tag_name IN (SELECT value FROM json_each((SELECT tag_names_json FROM filter_params)))
    ) = json_array_length((SELECT tag_names_json FROM filter_params))
  )
  AND (
    ?5 IS NULL
    OR EXISTS (
      SELECT 1
      FROM album_assets aa
      WHERE aa.asset_id = pa.asset_id
        AND aa.album_id = ?5
    )
  )
  AND (
    ?6 IS NULL
    OR EXISTS (
      SELECT 1
      FROM media_item_assets mia_name
      JOIN assets component_name ON component_name.asset_id = mia_name.asset_id
      WHERE mia_name.media_item_id = facts.media_item_id
        AND CASE COALESCE(?7, 'contains')
          WHEN 'matches' THEN component_name.original_filename LIKE ?6
          WHEN 'starts_with' THEN component_name.original_filename LIKE ?6 || '%'
          WHEN 'ends_with' THEN component_name.original_filename LIKE '%' || ?6
          ELSE component_name.original_filename LIKE '%' || ?6 || '%'
        END
    )
  )
  AND (?8 IS NULL OR COALESCE(pa.taken_time, pa.upload_time) >= ?8)
  AND (?9 IS NULL OR COALESCE(pa.taken_time, pa.upload_time) <= ?9)
  AND (
    ?10 IS NULL
    OR CASE ?10
      WHEN 'contains_raw' THEN facts.has_raw = 1
      WHEN 'jpeg_raw' THEN facts.has_raw = 1 AND facts.has_jpeg = 1
      WHEN 'raw_unpaired' THEN facts.has_raw = 1 AND facts.has_jpeg = 0
      WHEN 'no_raw' THEN facts.has_raw = 0
      WHEN 'live_photo' THEN facts.has_live_motion = 1
      ELSE false
    END
  )
  AND (
    ?11 IS NULL
    OR CASE ?11
      WHEN 'stacked' THEN facts.stack_id IS NOT NULL
      WHEN 'unstacked' THEN facts.stack_id IS NULL
      ELSE false
    END
  )
  AND (
    (SELECT stack_kinds_json FROM filter_params) IS NULL
    OR facts.stack_kind IN (SELECT value FROM json_each((SELECT stack_kinds_json FROM filter_params)))
  )
  AND (?12 IS NULL OR
    CASE
      WHEN ?12 = 0 THEN pa.rating IS NULL OR pa.rating = 0
      ELSE pa.rating = ?12
    END
  )
  AND (?13 IS NULL OR
    CASE
      WHEN ?13 = false THEN pa.liked IS NULL OR pa.liked = false
      ELSE pa.liked = true
    END
  )
  AND (?14 IS NULL OR json_extract(pa.specific_metadata, char(36) || '.camera_model') = ?14)
  AND (?15 IS NULL OR json_extract(pa.specific_metadata, char(36) || '.lens_model') = ?15)
  AND (
    ?16 IS NULL
    OR EXISTS (
      SELECT 1
      FROM location_cluster_assets lca
      JOIN location_clusters lc ON lc.cluster_id = lca.cluster_id
      JOIN location_search_fts lsf ON lsf.rowid = lc.rowid
      WHERE lca.asset_id = pa.asset_id
        AND location_search_fts MATCH ?16
    )
  )
ORDER BY COALESCE(pa.taken_time, pa.upload_time) DESC, facts.media_item_id DESC
LIMIT ?17`
	var rating, albumID any
	if f.Rating != nil {
		rating = int64(*f.Rating)
	}
	if f.AlbumID != nil {
		albumID = int64(*f.AlbumID)
	}
	var liked any
	if f.Liked != nil {
		liked = *f.Liked
	}
	rows := q.Rows(text, db.StringsParam(f.TagNames), db.StringsParam(f.StackKinds), f.AssetType, int64(user),
		albumID, f.FilenameContains, filenameOperator, from, to, opt(f.Composition), opt(f.StackMembership),
		rating, liked, f.CameraModel, f.LensModel, f.Place, f.Limit)
	out := []id.ID{}
	var item, primary string
	err := each(rows, func() error {
		if err := rows.Scan(&item, &primary); err != nil {
			return err
		}
		v, err := parseID(primary)
		if err != nil {
			return err
		}
		out = append(out, v)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("filter media items: %w", err)
	}
	return out, nil
}

// assetIDsByPersonIDs is the block GetAssetIDsByPersonIDs (agent_tools.sql:4).
func assetIDsByPersonIDs(q db.Query, user owner.UserID, people []int32, limit int64) ([]id.ID, error) {
	// sqlc:unsupported json_each the people are a json_each table of cluster ids
	rows := q.Rows(`WITH filter_params AS (
  SELECT CAST(?1 AS TEXT) AS person_ids_json
)
SELECT a.asset_id
FROM assets a
WHERE a.lifecycle_state = 'active'
  AND a.owner_id = ?2
  AND EXISTS (
    SELECT 1
    FROM face_items fi
    JOIN face_cluster_members fcm ON fcm.face_id = fi.id
    WHERE fi.asset_id = a.asset_id
      AND fcm.cluster_id IN (
        SELECT CAST(value AS INTEGER)
        FROM json_each((SELECT person_ids_json FROM filter_params))
      )
  )
ORDER BY COALESCE(a.taken_time, a.upload_time) DESC, a.asset_id DESC
LIMIT ?3`, db.IntegersParam(people), int64(user), limit)
	out, err := idRows(rows)
	if err != nil {
		return nil, fmt.Errorf("assets of people: %w", err)
	}
	return out, nil
}

// AestheticScore is one scored Asset of a set.
type AestheticScore struct {
	Asset id.ID
	Score float64
}

// AestheticScores is the block AgentAssetAestheticScores: the scored members,
// unscored ones omitted.
func AestheticScores(sc owner.Scope, ids []id.ID) db.Read[[]AestheticScore] {
	return func(q db.Query) ([]AestheticScore, error) {
		user, err := userOf(sc)
		if err != nil {
			return nil, err
		}
		// sqlc:unsupported json_each the set is a json_each table of the ids
		rows := q.Rows(`WITH filter_params AS (
  SELECT CAST(?1 AS TEXT) AS asset_ids_json
)
SELECT aqs.asset_id, aqs.score
FROM asset_quality_scores aqs
JOIN assets a USING (asset_id)
WHERE aqs.asset_id IN (SELECT value FROM json_each((SELECT asset_ids_json FROM filter_params)))
  AND a.owner_id = ?2
  AND a.lifecycle_state = 'active'`, db.IDsParam(ids), int64(user))
		out := []AestheticScore{}
		var s string
		var score float64
		err = each(rows, func() error {
			if err := rows.Scan(&s, &score); err != nil {
				return err
			}
			v, err := parseID(s)
			if err != nil {
				return err
			}
			out = append(out, AestheticScore{Asset: v, Score: score})
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("aesthetic scores: %w", err)
		}
		return out, nil
	}
}

// Inspection is one member's type and stored metadata (JSON text, empty for
// none).
type Inspection struct {
	Asset    id.ID
	Type     string
	Metadata string
}

// InspectAssets is the block AgentInspectAssets.
func InspectAssets(sc owner.Scope, ids []id.ID) db.Read[[]Inspection] {
	return func(q db.Query) ([]Inspection, error) {
		user, err := userOf(sc)
		if err != nil {
			return nil, err
		}
		// sqlc:unsupported json_each the set is a json_each table of the ids
		rows := q.Rows(`WITH filter_params AS (
  SELECT CAST(?1 AS TEXT) AS asset_ids_json
)
SELECT asset_id, type, specific_metadata
FROM assets
WHERE asset_id IN (SELECT value FROM json_each((SELECT asset_ids_json FROM filter_params)))
  AND owner_id = ?2
  AND lifecycle_state = 'active'`, db.IDsParam(ids), int64(user))
		out := []Inspection{}
		var s, typ string
		var meta *string
		err = each(rows, func() error {
			if err := rows.Scan(&s, &typ, &meta); err != nil {
				return err
			}
			v, err := parseID(s)
			if err != nil {
				return err
			}
			in := Inspection{Asset: v, Type: typ}
			if meta != nil {
				in.Metadata = *meta
			}
			out = append(out, in)
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("inspect assets: %w", err)
		}
		return out, nil
	}
}

// ReadOCRDocuments is the block AgentReadOCRDocuments: one row per stored
// text region in recognition order, or one row with empty text for a member
// without a result or without regions; members ordered by id.
func ReadOCRDocuments(sc owner.Scope, ids []id.ID) db.Read[[]agent.OCRRow] {
	return func(q db.Query) ([]agent.OCRRow, error) {
		user, err := userOf(sc)
		if err != nil {
			return nil, err
		}
		// sqlc:unsupported json_each the set is a json_each table of the ids
		rows := q.Rows(`WITH filter_params AS (
  SELECT CAST(?1 AS TEXT) AS asset_ids_json
)
SELECT
    a.asset_id,
    a.original_filename,
    a.type,
    CASE WHEN ocr.asset_id IS NULL THEN 0 ELSE 1 END AS has_ocr_result,
    COALESCE(ocr.total_count, 0) AS region_count,
    COALESCE(ti.text_content, '') AS text_content
FROM assets a
LEFT JOIN ocr_results ocr ON ocr.asset_id = a.asset_id
LEFT JOIN ocr_text_items ti ON ti.asset_id = ocr.asset_id
WHERE a.asset_id IN (SELECT value FROM json_each((SELECT asset_ids_json FROM filter_params)))
  AND a.owner_id = ?2
  AND a.lifecycle_state = 'active'
ORDER BY a.asset_id, ti.id ASC`, db.IDsParam(ids), int64(user))
		out := []agent.OCRRow{}
		var r agent.OCRRow
		var s string
		var has int64
		err = each(rows, func() error {
			if err := rows.Scan(&s, &r.Filename, &r.Type, &has, &r.RegionCount, &r.Text); err != nil {
				return err
			}
			v, err := parseID(s)
			if err != nil {
				return err
			}
			r.Asset, r.HasResult = v, has == 1
			out = append(out, r)
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("read OCR documents: %w", err)
		}
		return out, nil
	}
}

// Peek is one member as peek shows it.
type Peek struct {
	Asset      id.ID
	Filename   string
	Type       string
	CapturedAt time.Time
	Rating     *int64
	Liked      bool
	Place      string
	// People is the JSON array of the distinct named people, "[]" for none.
	People string
}

// PeekAssets is the block AgentPeekAssets.
func PeekAssets(sc owner.Scope, ids []id.ID) db.Read[[]Peek] {
	return func(q db.Query) ([]Peek, error) {
		user, err := userOf(sc)
		if err != nil {
			return nil, err
		}
		// sqlc:unsupported json_each the set is a json_each table of the ids
		rows := q.Rows(`WITH filter_params AS (
  SELECT CAST(?1 AS TEXT) AS asset_ids_json
)
SELECT
    a.asset_id,
    a.original_filename,
    a.type,
    COALESCE(a.taken_time, a.upload_time) AS captured_at,
    a.rating,
    a.liked,
    COALESCE((
        SELECT COALESCE(lc.label, lc.city, lc.region, lc.country)
        FROM location_cluster_assets lca
        JOIN location_clusters lc ON lc.cluster_id = lca.cluster_id
        WHERE lca.asset_id = a.asset_id
          AND COALESCE(lc.label, lc.city, lc.region, lc.country) IS NOT NULL
        LIMIT 1
    ), '') AS place,
    (
        SELECT json_group_array(DISTINCT fc.cluster_name)
        FROM face_items fi
        JOIN face_cluster_members fcm ON fcm.face_id = fi.id
        JOIN face_clusters fc ON fc.cluster_id = fcm.cluster_id
        WHERE fi.asset_id = a.asset_id
          AND fc.owner_id = ?2
          AND fc.cluster_name IS NOT NULL
          AND fc.cluster_name <> ''
    ) AS people
FROM assets a
WHERE a.asset_id IN (SELECT value FROM json_each((SELECT asset_ids_json FROM filter_params)))
  AND a.owner_id = ?2
  AND a.lifecycle_state = 'active'`, db.IDsParam(ids), int64(user))
		out := []Peek{}
		err = each(rows, func() error {
			var p Peek
			var s string
			var at db.Time
			var liked int64
			if err := rows.Scan(&s, &p.Filename, &p.Type, &at, &p.Rating, &liked, &p.Place, &p.People); err != nil {
				return err
			}
			v, err := parseID(s)
			if err != nil {
				return err
			}
			p.Asset, p.CapturedAt, p.Liked = v, at.Time, liked == 1
			out = append(out, p)
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("peek assets: %w", err)
		}
		return out, nil
	}
}

// RankByTime is the block AgentRankAssetIDsByTime: the members, oldest first.
func RankByTime(sc owner.Scope, ids []id.ID) db.Read[[]id.ID] {
	return func(q db.Query) ([]id.ID, error) {
		user, err := userOf(sc)
		if err != nil {
			return nil, err
		}
		// sqlc:unsupported json_each the set is a json_each table of the ids
		rows := q.Rows(`WITH filter_params AS (
  SELECT CAST(?1 AS TEXT) AS asset_ids_json
)
SELECT asset_id
FROM assets
WHERE asset_id IN (SELECT value FROM json_each((SELECT asset_ids_json FROM filter_params)))
  AND owner_id = ?2
  AND lifecycle_state = 'active'
ORDER BY COALESCE(taken_time, upload_time) ASC, asset_id ASC`, db.IDsParam(ids), int64(user))
		out, err := idRows(rows)
		if err != nil {
			return nil, fmt.Errorf("rank by time: %w", err)
		}
		return out, nil
	}
}

// RankByQuality is the block RankAssetIDsByQuality: the members, lowest
// quality first (the aesthetic score, else the old heuristic).
func RankByQuality(sc owner.Scope, ids []id.ID) db.Read[[]id.ID] {
	return func(q db.Query) ([]id.ID, error) {
		user, err := userOf(sc)
		if err != nil {
			return nil, err
		}
		// sqlc:unsupported json_each the set is a json_each table of the ids
		rows := q.Rows(`WITH filter_params AS (
  SELECT CAST(?1 AS TEXT) AS asset_ids_json
)
SELECT a.asset_id
FROM assets a
LEFT JOIN asset_quality_scores aqs ON aqs.asset_id = a.asset_id
WHERE a.asset_id IN (SELECT value FROM json_each((SELECT asset_ids_json FROM filter_params)))
  AND a.owner_id = ?2
  AND a.lifecycle_state = 'active'
ORDER BY COALESCE(
    aqs.score,
    1.0 + 0.45 * COALESCE(a.rating, 0) / 5.0
        + 0.20 * (CASE WHEN a.liked THEN 1.0 ELSE 0.0 END)
        + 0.35 * min(COALESCE(a.width, 0) * COALESCE(a.height, 0) / 24000000.0, 1.0)
) ASC, a.asset_id ASC`, db.IDsParam(ids), int64(user))
		out, err := idRows(rows)
		if err != nil {
			return nil, fmt.Errorf("rank by quality: %w", err)
		}
		return out, nil
	}
}

// CapturedTimes is the block AgentCapturedTimes, in no order.
func CapturedTimes(sc owner.Scope, ids []id.ID) db.Read[[]time.Time] {
	return func(q db.Query) ([]time.Time, error) {
		user, err := userOf(sc)
		if err != nil {
			return nil, err
		}
		// sqlc:unsupported json_each the set is a json_each table of the ids
		rows := q.Rows(`WITH filter_params AS (
  SELECT CAST(?1 AS TEXT) AS asset_ids_json
)
SELECT COALESCE(taken_time, upload_time) AS captured_at
FROM assets
WHERE asset_id IN (SELECT value FROM json_each((SELECT asset_ids_json FROM filter_params)))
  AND owner_id = ?2
  AND lifecycle_state = 'active'`, db.IDsParam(ids), int64(user))
		out := []time.Time{}
		var at db.Time
		err = each(rows, func() error {
			if err := rows.Scan(&at); err != nil {
				return err
			}
			out = append(out, at.Time)
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("captured times: %w", err)
		}
		return out, nil
	}
}

// PHash is one member's primary perceptual-hash embedding.
type PHash struct {
	Asset    id.ID
	FileSize int64
	Taken    *time.Time
	Upload   time.Time
	Rating   *int64
	Vector   db.Vector
}

// PHashEmbeddings is the old PHashEmbeddings: the set authorized as a whole,
// then the block GetPHashEmbeddingsByAssetIDs (duplicates.sql:39).
func PHashEmbeddings(sc owner.Scope, ids []id.ID) db.Read[[]PHash] {
	return func(q db.Query) ([]PHash, error) {
		ok, err := agentstore.Membership{}.Authorized(sc, ids)(q)
		if err != nil {
			return nil, err
		}
		// sqlc:unsupported json_each the set is a json_each table of the ids
		rows := q.Rows(`SELECT a.asset_id, content.file_size, a.taken_time, a.upload_time, a.rating, e.vector
FROM assets a
JOIN content_objects content ON content.content_id = a.content_id
JOIN embeddings e ON e.asset_id = a.asset_id
WHERE a.lifecycle_state = 'active'
  AND a.type = 'PHOTO'
  AND a.asset_id IN (SELECT value FROM json_each(?1))
  AND e.embedding_type = 'phash'
  AND e.is_primary = true`, db.IDsParam(ok))
		out := []PHash{}
		err = each(rows, func() error {
			var p PHash
			var s string
			var taken, upload db.Time
			if err := rows.Scan(&s, &p.FileSize, &taken, &upload, &p.Rating, &p.Vector); err != nil {
				return err
			}
			v, err := parseID(s)
			if err != nil {
				return err
			}
			p.Asset, p.Upload = v, upload.Time
			if taken.Valid {
				t := taken.Time
				p.Taken = &t
			}
			out = append(out, p)
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("perceptual hashes: %w", err)
		}
		return out, nil
	}
}
