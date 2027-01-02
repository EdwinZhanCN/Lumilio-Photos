package store

import (
	"fmt"
	"regexp"
	"strings"

	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/browse"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// The statements below are written with named parameters (:name) so that the
// filter is written once; compile turns each name into one numbered parameter.
var namedParam = regexp.MustCompile(`:[a-z_]+`)

func compile(text string, values map[string]any) (string, []any, error) {
	order := map[string]int{}
	var args []any
	var bad string
	out := namedParam.ReplaceAllStringFunc(text, func(m string) string {
		name := m[1:]
		n, ok := order[name]
		if !ok {
			v, known := values[name]
			if !known {
				bad = name
				return m
			}
			args = append(args, v)
			n = len(args)
			order[name] = n
		}
		return fmt.Sprintf("?%d", n)
	})
	if bad != "" {
		return "", nil, fmt.Errorf("browse store: statement names the parameter %q, which is not bound", bad)
	}
	return out, args, nil
}

// filterValues is every parameter of the eligible set, from the query
// parameters in the scope of the caller. ok is false for the invalid scope.
func filterValues(sc owner.Scope, p browse.Params, assets []id.ID) (map[string]any, bool) {
	arg, ok := ownerArg(sc)
	if !ok {
		return nil, false
	}
	// An Of scope overrides the owner a client asked for (legacy:
	// assetquery.ScopeToOwner); Everyone keeps it.
	ownerID := optInt(p.Owner)
	if arg != nil {
		ownerID = arg
	}
	return valueMap(ownerID, p, assets), true
}

// valueMap is the map filterValues and Shared bind: ownerID is nil (no owner
// predicate) or the user id, already decided by the caller.
func valueMap(ownerID any, p browse.Params, assets []id.ID) map[string]any {
	var repository any
	if p.Repository != nil {
		repository = *p.Repository
	}
	person, album, rating := optInt(p.Person), optInt(p.Album), optInt(p.Rating)
	var composition, membership any
	if p.Composition != "" {
		composition = p.Composition
	}
	if p.StackMembership != "" {
		membership = p.StackMembership
	}
	var query any
	if p.Query != "" {
		query = p.Query
	}
	var assetIDs any
	if s := db.IDsParam(assets); s != nil {
		assetIDs = *s
	} else if assets != nil {
		assetIDs = "[]"
	}
	var types any
	if s := db.StringsParam(p.AssetTypes); s != nil {
		types = *s
	}
	return map[string]any{
		"asset_ids": assetIDs, "asset_types": types, "tag_names": optList(p.TagNames), "stack_kinds": optList(p.StackKinds),
		"lifecycle_state": optText(p.Lifecycle), "query": query, "asset_type": optText(p.AssetType), "owner_id": ownerID,
		"repository_id": repository, "folder_path": optText(p.FolderPath), "folder_recursive": optBool(p.FolderRecursive),
		"person_id": person, "album_id": album, "tag_name": optText(p.TagName), "tag_source": optText(p.TagSource),
		"filename_val": optText(p.FilenameValue), "filename_operator": optText(p.FilenameOperator),
		"date_from": optMicros(p.DateFrom), "date_to": optMicros(p.DateTo),
		"composition": composition, "stack_membership": membership, "rating": rating, "liked": optBool(p.Liked),
		"camera_model": optText(p.CameraModel), "lens_model": optText(p.LensModel),
		"location_north": optFloat(p.North), "location_south": optFloat(p.South),
		"location_east": optFloat(p.East), "location_west": optFloat(p.West),
		"sort_by": p.SortBy, "limit": int64(p.Limit), "offset": int64(p.Offset),
	}
}

// factsCTE is the old media_item_browse_facts view: one row per media item
// and, when it is in a stack, per membership, with the composition of its
// components and whether it has joined the library (INV-14).
var factsCTE = `media_item_browse_facts AS (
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

const filterParamsCTE = `filter_params AS (
  SELECT
    CAST(:asset_ids AS TEXT) AS asset_ids_json,
    CAST(:asset_types AS TEXT) AS asset_types_json,
    CAST(:tag_names AS TEXT) AS tag_names_json,
    CAST(:stack_kinds AS TEXT) AS stack_kinds_json
)`

// eligibleCTE is the media items the filters let through, one row each (or one
// per stack membership), with the facts the page reads.
const eligibleCTE = `eligible AS (
  SELECT
    facts.media_item_id, facts.media_kind, facts.primary_asset_id, facts.component_count,
    facts.has_raw, facts.has_jpeg, facts.has_edited, facts.has_live_motion,
    facts.stack_id, facts.stack_position, facts.stack_kind
  FROM media_item_browse_facts facts
  JOIN assets pa ON pa.asset_id = facts.primary_asset_id
  WHERE pa.lifecycle_state = COALESCE(:lifecycle_state, 'active')
    AND (facts.listable = 1 OR pa.lifecycle_state <> 'active')
    AND (
      (SELECT asset_ids_json FROM filter_params) IS NULL
      OR EXISTS (
        SELECT 1 FROM media_item_assets mia_scope
        WHERE mia_scope.media_item_id = facts.media_item_id
          AND mia_scope.asset_id IN (SELECT value FROM json_each((SELECT asset_ids_json FROM filter_params)))
      )
    )
    AND (
      :query IS NULL
      OR EXISTS (
        SELECT 1 FROM media_item_assets mia_query
        JOIN assets component_query ON component_query.asset_id = mia_query.asset_id
        WHERE mia_query.media_item_id = facts.media_item_id
          AND component_query.original_filename LIKE '%' || :query || '%'
      )
    )
    AND (:asset_type IS NULL OR pa.type = :asset_type)
    AND (
      (SELECT asset_types_json FROM filter_params) IS NULL
      OR pa.type IN (SELECT value FROM json_each((SELECT asset_types_json FROM filter_params)))
    )
    AND (:owner_id IS NULL OR facts.owner_id = :owner_id)
    AND (:repository_id IS NULL OR EXISTS (
      SELECT 1 FROM repository_entries occurrence
      WHERE occurrence.asset_id = pa.asset_id
        AND occurrence.repository_id = :repository_id
        AND occurrence.state = CASE COALESCE(:lifecycle_state, 'active')
          WHEN 'active' THEN 'present'
          ELSE COALESCE(:lifecycle_state, 'active')
        END
    ))
    AND (
      :folder_path IS NULL
      OR EXISTS (
        SELECT 1 FROM active_asset_occurrence_paths occurrence_path
        WHERE occurrence_path.asset_id = pa.asset_id
          AND (:repository_id IS NULL OR occurrence_path.repository_id = :repository_id)
          AND CASE
            WHEN :folder_path = '' THEN
              COALESCE(:folder_recursive, true)
              OR instr(occurrence_path.relative_path, '/') = 0
            ELSE
              occurrence_path.relative_path LIKE :folder_path || '/%'
              AND (
                COALESCE(:folder_recursive, true)
                OR instr(substr(occurrence_path.relative_path, length(:folder_path) + 2), '/') = 0
              )
          END
      )
    )
    AND (
      :person_id IS NULL
      OR EXISTS (
        SELECT 1 FROM face_cluster_members fcm
        JOIN face_items fi_person ON fi_person.id = fcm.face_id
        WHERE fcm.cluster_id = :person_id
          AND fi_person.asset_id = pa.asset_id
      )
    )
    AND (
      :album_id IS NULL
      OR EXISTS (
        SELECT 1 FROM album_assets aa
        WHERE aa.asset_id = pa.asset_id AND aa.album_id = :album_id
      )
    )
    AND (
      :tag_name IS NULL
      OR EXISTS (
        SELECT 1 FROM asset_tags at
        JOIN tags t ON t.tag_id = at.tag_id
        WHERE at.asset_id = pa.asset_id
          AND t.tag_name = :tag_name
          AND (:tag_source IS NULL OR at.source = :tag_source)
      )
    )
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
      :filename_val IS NULL
      OR EXISTS (
        SELECT 1 FROM media_item_assets mia_name
        JOIN assets component_name ON component_name.asset_id = mia_name.asset_id
        WHERE mia_name.media_item_id = facts.media_item_id
          AND CASE COALESCE(:filename_operator, 'contains')
            WHEN 'matches' THEN component_name.original_filename LIKE :filename_val
            WHEN 'starts_with' THEN component_name.original_filename LIKE :filename_val || '%'
            WHEN 'ends_with' THEN component_name.original_filename LIKE '%' || :filename_val
            ELSE component_name.original_filename LIKE '%' || :filename_val || '%'
          END
      )
    )
    AND (:date_from IS NULL OR COALESCE(pa.taken_time, pa.upload_time) >= :date_from)
    AND (:date_to IS NULL OR COALESCE(pa.taken_time, pa.upload_time) <= :date_to)
    AND (
      :composition IS NULL
      OR CASE :composition
        WHEN 'contains_raw' THEN facts.has_raw = 1
        WHEN 'jpeg_raw' THEN facts.has_raw = 1 AND facts.has_jpeg = 1
        WHEN 'raw_unpaired' THEN facts.has_raw = 1 AND facts.has_jpeg = 0
        WHEN 'no_raw' THEN facts.has_raw = 0
        WHEN 'live_photo' THEN facts.has_live_motion = 1
        ELSE false
      END
    )
    AND (
      :stack_membership IS NULL
      OR CASE :stack_membership
        WHEN 'stacked' THEN facts.stack_id IS NOT NULL
        WHEN 'unstacked' THEN facts.stack_id IS NULL
        ELSE false
      END
    )
    AND (
      (SELECT stack_kinds_json FROM filter_params) IS NULL
      OR facts.stack_kind IN (SELECT value FROM json_each((SELECT stack_kinds_json FROM filter_params)))
    )
    AND (:rating IS NULL OR
      CASE
        WHEN :rating = 0 THEN pa.rating IS NULL OR pa.rating = 0
        ELSE pa.rating = :rating
      END
    )
    AND (:liked IS NULL OR
      CASE
        WHEN :liked = false THEN pa.liked IS NULL OR pa.liked = false
        ELSE pa.liked = true
      END
    )
    AND (:camera_model IS NULL OR json_extract(pa.specific_metadata, char(36) || '.camera_model') = :camera_model)
    AND (:lens_model IS NULL OR json_extract(pa.specific_metadata, char(36) || '.lens_model') = :lens_model)
    AND (
      :location_north IS NULL
      OR :location_south IS NULL
      OR :location_east IS NULL
      OR :location_west IS NULL
      OR (
        pa.gps_latitude IS NOT NULL
        AND pa.gps_longitude IS NOT NULL
        AND pa.gps_latitude
          BETWEEN min(:location_south, :location_north)
          AND max(:location_south, :location_north)
        AND (
          CASE
            WHEN :location_west <= :location_east THEN
              pa.gps_longitude BETWEEN :location_west AND :location_east
            ELSE
              pa.gps_longitude >= :location_west
              OR pa.gps_longitude <= :location_east
          END
        )
      )
    )
)`

// stackCoversCTE is, per stack, the media item that stands for it: the
// designated cover when it is visible, else the lowest-position visible member.
const stackCoversCTE = `stack_covers AS (
  SELECT ranked.stack_id, ranked.media_item_id AS cover_media_item_id
  FROM (
    SELECT
      asm.stack_id,
      asm.media_item_id,
      ROW_NUMBER() OVER (
        PARTITION BY asm.stack_id
        ORDER BY
          (asm.media_item_id = s.cover_media_item_id) DESC,
          asm.position IS NULL,
          asm.position,
          asm.media_item_id
      ) AS cover_rank
    FROM asset_stack_members asm
    JOIN asset_stacks s ON s.stack_id = asm.stack_id
    JOIN media_items mi ON mi.media_item_id = asm.media_item_id
    JOIN assets a ON a.asset_id = mi.primary_asset_id
    WHERE a.lifecycle_state = COALESCE(:lifecycle_state, 'active')
  ) ranked
  WHERE ranked.cover_rank = 1
)`

const sortTime = `CASE WHEN :sort_by = 'recently_added' THEN %[1]s.upload_time ELSE COALESCE(%[1]s.taken_time, %[1]s.upload_time) END`

func sortTimeOf(alias string) string { return strings.ReplaceAll(sortTime, "%[1]s", alias) }

// with is the WITH clause every statement of the eligible set starts with.
func with(extra ...string) string {
	parts := append([]string{filterParamsCTE, factsCTE, eligibleCTE}, extra...)
	return "WITH " + strings.Join(parts, ",\n")
}

var (
	countItemsSQL = with() + `
SELECT COUNT(*) FROM eligible`

	countFilesSQL = with() + `
SELECT COUNT(*)
FROM eligible e
JOIN media_item_assets mia ON mia.media_item_id = e.media_item_id
JOIN assets component ON component.asset_id = mia.asset_id
WHERE component.lifecycle_state = COALESCE(:lifecycle_state, 'active')`

	countCollapsedSQL = with() + `
SELECT COUNT(*)
FROM (
  SELECT CASE WHEN stack_id IS NULL THEN media_item_id ELSE stack_id END AS browse_id
  FROM eligible
  GROUP BY 1
) browse_rows`

	expandedSQL = with() + `
SELECT e.media_item_id, e.media_kind, e.component_count, e.has_raw, e.has_jpeg, e.has_edited, e.has_live_motion, e.stack_id, e.stack_kind, ` + assetColumns("pa") + `
FROM eligible e
JOIN assets pa ON pa.asset_id = e.primary_asset_id
ORDER BY ` + sortTimeOf("pa") + ` DESC, e.media_item_id DESC
LIMIT :limit OFFSET :offset`

	collapsedSQL = with(stackCoversCTE, `stack_members_all AS (
  SELECT
    ordered.stack_id,
    json_group_array(json_object(
      'media_item_id', ordered.media_item_id,
      'primary_asset_id', ordered.primary_asset_id
    )) AS member_items
  FROM (
    SELECT asm.stack_id, asm.media_item_id, mi.primary_asset_id
    FROM asset_stack_members asm
    JOIN media_items mi ON mi.media_item_id = asm.media_item_id
    JOIN assets a ON a.asset_id = mi.primary_asset_id
    WHERE a.lifecycle_state = COALESCE(:lifecycle_state, 'active')
    ORDER BY asm.stack_id, asm.position IS NULL, asm.position, asm.media_item_id
  ) AS ordered
  GROUP BY ordered.stack_id
)`, `stack_matches AS (
  SELECT
    matched.stack_id,
    matched.stack_kind,
    json_group_array(json_object(
      'media_item_id', matched.media_item_id,
      'primary_asset_id', matched.primary_asset_id
    )) AS matched_items
  FROM (
    SELECT e.stack_id, e.stack_kind, e.media_item_id, e.primary_asset_id
    FROM eligible e
    WHERE e.stack_id IS NOT NULL
    ORDER BY e.stack_id, e.stack_position IS NULL, e.stack_position, e.media_item_id
  ) AS matched
  GROUP BY matched.stack_id, matched.stack_kind
)`, `browse_rows AS (
  SELECT
    'media_item' AS item_type, NULL AS stack_id, NULL AS stack_kind, e.media_item_id AS cover_media_item_id,
    NULL AS member_items, NULL AS matched_items
  FROM eligible e
  WHERE e.stack_id IS NULL
  UNION ALL
  SELECT
    'stack' AS item_type, sm.stack_id, sm.stack_kind, sc.cover_media_item_id, sma.member_items, sm.matched_items
  FROM stack_matches sm
  JOIN stack_covers sc ON sc.stack_id = sm.stack_id
  LEFT JOIN stack_members_all sma ON sma.stack_id = sm.stack_id
)`, `paged AS (
  SELECT
    br.item_type, br.stack_id, br.stack_kind, br.cover_media_item_id, br.member_items, br.matched_items,
    cover_facts.media_kind AS cover_media_kind,
    cover_facts.primary_asset_id AS cover_primary_asset_id,
    cover_facts.component_count AS cover_component_count,
    cover_facts.has_raw AS cover_has_raw,
    cover_facts.has_jpeg AS cover_has_jpeg,
    cover_facts.has_edited AS cover_has_edited,
    cover_facts.has_live_motion AS cover_has_live_motion,
    `+sortTimeOf("cover_pa")+` AS sort_time
  FROM browse_rows br
  JOIN media_item_browse_facts cover_facts ON cover_facts.media_item_id = br.cover_media_item_id
  JOIN assets cover_pa ON cover_pa.asset_id = cover_facts.primary_asset_id
  ORDER BY sort_time DESC, br.cover_media_item_id DESC
  LIMIT :limit OFFSET :offset
)`) + `
SELECT
  p.item_type, p.stack_id, p.stack_kind, p.cover_media_item_id, p.cover_media_kind,
  CAST(p.cover_component_count AS INTEGER), CAST(p.cover_has_raw AS INTEGER), CAST(p.cover_has_jpeg AS INTEGER),
  CAST(p.cover_has_edited AS INTEGER), CAST(p.cover_has_live_motion AS INTEGER),
  p.member_items, p.matched_items, ` + assetColumns("cover_pa") + `
FROM paged p
JOIN assets cover_pa ON cover_pa.asset_id = p.cover_primary_asset_id
ORDER BY p.sort_time DESC, p.cover_media_item_id DESC`

	timelineExpandedSQL = with() + `
SELECT ` + sortTimeOf("pa") + ` AS sort_time, pa.capture_offset_minutes
FROM eligible e
JOIN assets pa ON pa.asset_id = e.primary_asset_id
ORDER BY sort_time DESC, e.media_item_id DESC`

	timelineCollapsedSQL = with(stackCoversCTE, `browse_rows AS (
  SELECT e.media_item_id AS cover_media_item_id FROM eligible e WHERE e.stack_id IS NULL
  UNION ALL
  SELECT sc.cover_media_item_id
  FROM (SELECT DISTINCT stack_id FROM eligible WHERE stack_id IS NOT NULL) sm
  JOIN stack_covers sc ON sc.stack_id = sm.stack_id
)`) + `
SELECT ` + sortTimeOf("cover_pa") + ` AS sort_time, cover_pa.capture_offset_minutes
FROM browse_rows br
JOIN media_item_browse_facts cover_facts ON cover_facts.media_item_id = br.cover_media_item_id
JOIN assets cover_pa ON cover_pa.asset_id = cover_facts.primary_asset_id
ORDER BY sort_time DESC, br.cover_media_item_id DESC`
)
