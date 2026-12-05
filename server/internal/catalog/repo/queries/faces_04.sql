-- name: ListPersonFacesScoped :many
SELECT
    fi.id,
    fi.asset_id,
    fi.confidence,
    fi.is_primary,
    fi.crop_name,
    COALESCE(fcm.is_manual, false) AS is_manual,
    a.original_filename,
    a.taken_time,
    a.upload_time
FROM face_cluster_members fcm
JOIN face_items fi ON fi.id = fcm.face_id
JOIN assets a ON a.asset_id = fi.asset_id
WHERE fcm.cluster_id = sqlc.arg('cluster_id')
  AND COALESCE(a.lifecycle_state, 'active') = 'active'
  AND (sqlc.narg('repository_id') IS NULL OR EXISTS (
    SELECT 1 FROM active_asset_occurrences occurrence
    WHERE occurrence.asset_id = a.asset_id
      AND occurrence.repository_id = sqlc.narg('repository_id')
  ))
  AND (sqlc.narg('owner_id') IS NULL OR a.owner_id = sqlc.narg('owner_id'))
ORDER BY COALESCE(fi.is_primary, false) DESC, fi.confidence DESC, COALESCE(fi.face_size, 0) DESC, fi.id ASC
LIMIT sqlc.arg('limit') OFFSET sqlc.arg('offset');

-- name: CountPersonFacesScoped :one
SELECT COUNT(*)
FROM face_cluster_members fcm
JOIN face_items fi ON fi.id = fcm.face_id
JOIN assets a ON a.asset_id = fi.asset_id
WHERE fcm.cluster_id = sqlc.arg('cluster_id')
  AND COALESCE(a.lifecycle_state, 'active') = 'active'
  AND (sqlc.narg('repository_id') IS NULL OR EXISTS (
    SELECT 1 FROM active_asset_occurrences occurrence
    WHERE occurrence.asset_id = a.asset_id
      AND occurrence.repository_id = sqlc.narg('repository_id')
  ))
  AND (sqlc.narg('owner_id') IS NULL OR a.owner_id = sqlc.narg('owner_id'));

-- name: GetPersonFaceScoped :one
SELECT
    fi.id,
    fi.asset_id,
    fi.confidence,
    fi.is_primary,
    fi.crop_fence,
    fi.crop_version,
    fi.crop_name,
    fi.repository_id,
    a.owner_id
FROM face_cluster_members fcm
JOIN face_items fi ON fi.id = fcm.face_id
JOIN assets a ON a.asset_id = fi.asset_id
WHERE fcm.cluster_id = sqlc.arg('cluster_id')
  AND fi.id = sqlc.arg('face_id')
  AND COALESCE(a.lifecycle_state, 'active') = 'active'
	AND fi.repository_id IS NOT NULL
	AND (sqlc.narg('repository_id') IS NULL OR EXISTS (
	  SELECT 1 FROM active_asset_occurrences occurrence
	  WHERE occurrence.asset_id = a.asset_id
	    AND occurrence.repository_id = sqlc.narg('repository_id')
	))
  AND (sqlc.narg('owner_id') IS NULL OR a.owner_id = sqlc.narg('owner_id'));

-- name: GetFaceForCorrectionScoped :one
SELECT
    fi.id,
    fi.asset_id,
    fi.confidence,
    fi.repository_id,
    a.owner_id
FROM face_items fi
JOIN assets a ON a.asset_id = fi.asset_id
WHERE fi.id = sqlc.arg('face_id')
  AND COALESCE(a.lifecycle_state, 'active') = 'active'
	AND fi.repository_id IS NOT NULL
	AND (sqlc.narg('repository_id') IS NULL OR EXISTS (
	  SELECT 1 FROM active_asset_occurrences occurrence
	  WHERE occurrence.asset_id = a.asset_id
	    AND occurrence.repository_id = sqlc.narg('repository_id')
	))
  AND (sqlc.narg('owner_id') IS NULL OR a.owner_id = sqlc.narg('owner_id'));

-- name: MoveClusterMembersToClusterManual :exec
UPDATE face_cluster_members
SET cluster_id = sqlc.arg('target_cluster_id'),
    is_manual = true
WHERE cluster_id = sqlc.arg('source_cluster_id');

-- name: ListManualFaceAssignmentsForAsset :many
-- A user's manual person assignments on an Asset's faces, with the face box,
-- captured before a re-detection replaces the faces.
SELECT m.cluster_id, f.bounding_box
FROM face_cluster_members m
JOIN face_items f ON f.id = m.face_id
WHERE f.asset_id = sqlc.arg(asset_id)
  AND m.is_manual = 1
ORDER BY m.cluster_id, f.id;
