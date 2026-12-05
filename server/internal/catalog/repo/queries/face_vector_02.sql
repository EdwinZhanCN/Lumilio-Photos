-- name: ListFaceNeighbors :many
-- A face's neighbours within the recognition distance, nearest first. A
-- recognition plan reads them on the query-only pool before its writer
-- transaction. Clusters span repositories, so neighbours are owner-wide and
-- never repository-filtered; the asset whose faces the transaction replaces
-- is excluded.
SELECT
    fi.id,
    fi.confidence,
    fi.face_size,
    fi.embedding,
    COALESCE(fcm.cluster_id, 0) AS cluster_id,
    CAST(1.0 - vec1_cos_distance(fi.embedding, sqlc.arg('embedding_query')) AS REAL) AS similarity
FROM face_items fi
JOIN assets a ON a.asset_id = fi.asset_id
LEFT JOIN face_cluster_members fcm ON fcm.face_id = fi.id
WHERE fi.id != sqlc.arg('id')
  AND fi.asset_id != sqlc.arg('asset_id')
  AND COALESCE(a.lifecycle_state, 'active') = 'active'
  AND COALESCE(a.owner_id, -1) = COALESCE(sqlc.narg('owner_id'), -1)
  AND COALESCE(fi.embedding_model, '') = COALESCE(sqlc.narg('embedding_model'), '')
  AND fi.embedding IS NOT NULL
  AND fi.confidence >= sqlc.arg('min_confidence')
  AND COALESCE(fi.face_size, 0) >= sqlc.arg('min_face_size')
  AND 1.0 - vec1_cos_distance(fi.embedding, sqlc.arg('embedding_query'))
      >= CAST(sqlc.arg('min_similarity') AS REAL)
ORDER BY similarity DESC, fi.confidence DESC, COALESCE(fi.face_size, 0) DESC, fi.id ASC
LIMIT sqlc.arg('limit');

-- name: GetFaceItemHighWater :one
-- The largest face id. Face ids are never reused, so every face a plan did
-- not see has a larger id.
SELECT CAST(COALESCE(MAX(id), 0) AS INTEGER) AS high_water FROM face_items;

-- name: ListFaceItemsAfter :many
-- The recognition candidates inserted after a plan read its high-water id:
-- a range on the rowid that a recognition transaction re-reads, bounded by
-- the limit.
SELECT fi.id, fi.confidence, fi.face_size, fi.embedding, COALESCE(fcm.cluster_id, 0) AS cluster_id
FROM face_items fi
JOIN assets a ON a.asset_id = fi.asset_id
LEFT JOIN face_cluster_members fcm ON fcm.face_id = fi.id
WHERE fi.id > sqlc.arg('after_id')
  AND COALESCE(a.lifecycle_state, 'active') = 'active'
  AND COALESCE(a.owner_id, -1) = COALESCE(sqlc.narg('owner_id'), -1)
  AND COALESCE(fi.embedding_model, '') = COALESCE(sqlc.narg('embedding_model'), '')
  AND fi.embedding IS NOT NULL
  AND fi.confidence >= sqlc.arg('min_confidence')
  AND COALESCE(fi.face_size, 0) >= sqlc.arg('min_face_size')
ORDER BY fi.id ASC
LIMIT sqlc.arg('limit');
