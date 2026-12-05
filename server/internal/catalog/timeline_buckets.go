package catalog

import (
	"context"
	"database/sql"
	"errors"

	"github.com/google/uuid"

	"server/internal/catalog/catalogtx"
	"server/internal/catalog/dbtypes"
)

// TimelineFilterParams carries the unified browse filter parameters used to
// scan ordered sort timestamps for monthly timeline bucketing.
type TimelineFilterParams struct {
	AssetIDs         any
	AssetTypes       any
	TagNames         any
	StackKinds       any
	LifecycleState   *string
	Query            *string
	AssetType        *string
	OwnerID          *int32
	RepositoryID     uuid.NullUUID
	FolderPath       *string
	FolderRecursive  *bool
	PersonID         *int32
	AlbumID          *int32
	TagName          *string
	TagSource        *string
	FilenameVal      *string
	FilenameOperator *string
	DateFrom         dbtypes.Timestamp
	DateTo           dbtypes.Timestamp
	Composition      *string
	StackMembership  *string
	Rating           *int32
	Liked            *bool
	CameraModel      *string
	LensModel        *string
	LocationNorth    *float64
	LocationSouth    *float64
	LocationEast     *float64
	LocationWest     *float64
	SortBy           *string
}

// TimelineTimestampRow is one visible browse row's ordering timestamp (Unix
// microseconds) and optional capture UTC offset in minutes.
type TimelineTimestampRow struct {
	SortTimeMicros       int64
	CaptureOffsetMinutes *int32
}

const timelineEligibleCTE = `
WITH filter_params AS (
  SELECT
    CAST(:asset_ids AS TEXT) AS asset_ids_json,
    CAST(:asset_types AS TEXT) AS asset_types_json,
    CAST(:tag_names AS TEXT) AS tag_names_json,
    CAST(:stack_kinds AS TEXT) AS stack_kinds_json
),
eligible AS (
  SELECT
    facts.media_item_id,
    facts.primary_asset_id,
    facts.stack_id
  FROM media_item_browse_facts facts
  JOIN assets pa ON pa.asset_id = facts.primary_asset_id
  WHERE pa.lifecycle_state = COALESCE(:lifecycle_state, 'active')
    AND (facts.listable = 1 OR pa.lifecycle_state <> 'active')
    AND (
      (SELECT asset_ids_json FROM filter_params) IS NULL
      OR EXISTS (
        SELECT 1
        FROM media_item_assets mia_scope
        WHERE mia_scope.media_item_id = facts.media_item_id
          AND mia_scope.asset_id IN (SELECT value FROM json_each((SELECT asset_ids_json FROM filter_params)))
      )
    )
    AND (
      :query IS NULL
      OR EXISTS (
        SELECT 1
        FROM media_item_assets mia_query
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
        SELECT 1
        FROM face_cluster_members fcm
        JOIN face_items fi_person ON fi_person.id = fcm.face_id
        WHERE fcm.cluster_id = :person_id
          AND fi_person.asset_id = pa.asset_id
      )
    )
    AND (
      :album_id IS NULL
      OR EXISTS (
        SELECT 1
        FROM album_assets aa
        WHERE aa.asset_id = pa.asset_id
          AND aa.album_id = :album_id
      )
    )
    AND (
      :tag_name IS NULL
      OR EXISTS (
        SELECT 1
        FROM asset_tags at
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
        SELECT 1
        FROM media_item_assets mia_name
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

const collapsedTimelineTimestampsSQL = timelineEligibleCTE + `,
stack_covers AS (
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
),
browse_rows AS (
  SELECT e.media_item_id AS cover_media_item_id
  FROM eligible e
  WHERE e.stack_id IS NULL
  UNION ALL
  SELECT sc.cover_media_item_id
  FROM (SELECT DISTINCT stack_id FROM eligible WHERE stack_id IS NOT NULL) sm
  JOIN stack_covers sc ON sc.stack_id = sm.stack_id
)
SELECT
  CASE
    WHEN :sort_by = 'recently_added' THEN cover_pa.upload_time
    ELSE COALESCE(cover_pa.taken_time, cover_pa.upload_time)
  END AS sort_time,
  cover_pa.capture_offset_minutes
FROM browse_rows br
JOIN media_item_browse_facts cover_facts ON cover_facts.media_item_id = br.cover_media_item_id
JOIN assets cover_pa ON cover_pa.asset_id = cover_facts.primary_asset_id
ORDER BY sort_time DESC, br.cover_media_item_id DESC`

const expandedTimelineTimestampsSQL = timelineEligibleCTE + `
SELECT
  CASE
    WHEN :sort_by = 'recently_added' THEN pa.upload_time
    ELSE COALESCE(pa.taken_time, pa.upload_time)
  END AS sort_time,
  pa.capture_offset_minutes
FROM eligible e
JOIN assets pa ON pa.asset_id = e.primary_asset_id
ORDER BY sort_time DESC, e.media_item_id DESC`

// QueryTimelineTimestamps returns every visible browse row's ordering
// timestamp and capture offset in exact gallery order so callers can bucket
// months in the viewer's timezone and compute exact list offsets.
func QueryTimelineTimestamps(ctx context.Context, reader *catalogtx.Reader, params TimelineFilterParams, expanded bool) ([]TimelineTimestampRow, error) {
	if reader == nil {
		return nil, errors.New("catalog reader is unavailable")
	}
	args := []any{
		sql.Named("asset_ids", params.AssetIDs),
		sql.Named("asset_types", params.AssetTypes),
		sql.Named("tag_names", params.TagNames),
		sql.Named("stack_kinds", params.StackKinds),
		sql.Named("lifecycle_state", params.LifecycleState),
		sql.Named("query", params.Query),
		sql.Named("asset_type", params.AssetType),
		sql.Named("owner_id", params.OwnerID),
		sql.Named("repository_id", params.RepositoryID),
		sql.Named("folder_path", params.FolderPath),
		sql.Named("folder_recursive", params.FolderRecursive),
		sql.Named("person_id", params.PersonID),
		sql.Named("album_id", params.AlbumID),
		sql.Named("tag_name", params.TagName),
		sql.Named("tag_source", params.TagSource),
		sql.Named("filename_val", params.FilenameVal),
		sql.Named("filename_operator", params.FilenameOperator),
		sql.Named("date_from", params.DateFrom),
		sql.Named("date_to", params.DateTo),
		sql.Named("composition", params.Composition),
		sql.Named("stack_membership", params.StackMembership),
		sql.Named("rating", params.Rating),
		sql.Named("liked", params.Liked),
		sql.Named("camera_model", params.CameraModel),
		sql.Named("lens_model", params.LensModel),
		sql.Named("location_north", params.LocationNorth),
		sql.Named("location_south", params.LocationSouth),
		sql.Named("location_east", params.LocationEast),
		sql.Named("location_west", params.LocationWest),
		sql.Named("sort_by", params.SortBy),
	}
	var rows *sql.Rows
	var err error
	if expanded {
		rows, err = reader.Statements().QueryContext(ctx, expandedTimelineTimestampsSQL, args...)
	} else {
		rows, err = reader.Statements().QueryContext(ctx, collapsedTimelineTimestampsSQL, args...)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make([]TimelineTimestampRow, 0, 256)
	for rows.Next() {
		var sortTime int64
		var captureOffset sql.NullInt32
		if err := rows.Scan(&sortTime, &captureOffset); err != nil {
			return nil, err
		}
		var offsetPtr *int32
		if captureOffset.Valid {
			v := captureOffset.Int32
			offsetPtr = &v
		}
		result = append(result, TimelineTimestampRow{
			SortTimeMicros:       sortTime,
			CaptureOffsetMinutes: offsetPtr,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}
