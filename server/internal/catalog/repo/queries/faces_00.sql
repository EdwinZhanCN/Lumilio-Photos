-- name: CreateFaceResult :one
INSERT INTO face_results (
    asset_id, model_id, total_faces, processing_time_ms, created_at, updated_at
)
VALUES (
    ?1, ?2, ?3, ?4,
    CAST(unixepoch('subsec') * 1000000 AS INTEGER),
    CAST(unixepoch('subsec') * 1000000 AS INTEGER)
)
RETURNING *;

-- name: DeleteFaceResultByAsset :exec
DELETE FROM face_results WHERE asset_id = ?1;

-- name: CreateFaceItem :one
INSERT INTO face_items (
    asset_id, face_id, bounding_box, confidence, age_group, gender,
    ethnicity, expression, face_size, crop_fence, crop_version, crop_name,
    embedding, embedding_model, is_primary, quality_score, blur_score,
    pose_angles, repository_id, created_at
)
VALUES (
    ?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13, ?14, ?15, ?16,
    ?17, ?18, ?19,
    CAST(unixepoch('subsec') * 1000000 AS INTEGER)
)
RETURNING *;

-- name: GetFaceItemsByAsset :many
SELECT * FROM face_items
WHERE asset_id = ?1
ORDER BY is_primary DESC, confidence DESC;

-- name: GetFaceItemByID :one
SELECT * FROM face_items
WHERE id = ?1;

-- name: DeleteFaceItemsByAsset :exec
DELETE FROM face_items WHERE asset_id = ?1;

-- name: CreateFaceCluster :one
-- owner_id is the cluster's structural owner (rule: a cluster never spans
-- owners). NULL means the cluster groups ownerless assets and is admin-only.
INSERT INTO face_clusters (
    owner_id, cluster_name, representative_face_id, confidence_score, is_confirmed,
    created_at, updated_at
)
VALUES (
    sqlc.narg('owner_id'),
    sqlc.arg('cluster_name'),
    sqlc.arg('representative_face_id'),
    sqlc.arg('confidence_score'),
    sqlc.arg('is_confirmed'),
    CAST(unixepoch('subsec') * 1000000 AS INTEGER),
    CAST(unixepoch('subsec') * 1000000 AS INTEGER)
)
RETURNING *;

-- name: GetFaceClusterByID :one
SELECT * FROM face_clusters
WHERE cluster_id = ?1;

-- name: DeleteFaceCluster :exec
DELETE FROM face_clusters WHERE cluster_id = ?1;

-- name: CreateFaceClusterMember :one
INSERT INTO face_cluster_members (
    cluster_id, face_id, similarity_score, confidence, is_manual, created_at
)
VALUES (?1, ?2, ?3, ?4, ?5, CAST(unixepoch('subsec') * 1000000 AS INTEGER))
RETURNING *;

-- name: GetFaceClusterMembers :many
SELECT fi.*, fcm.similarity_score, fcm.confidence, fcm.is_manual
FROM face_cluster_members fcm
JOIN face_items fi ON fcm.face_id = fi.id
WHERE fcm.cluster_id = ?1
ORDER BY fcm.confidence DESC;

-- name: DeleteFaceClusterMember :exec
DELETE FROM face_cluster_members
WHERE cluster_id = ?1 AND face_id = ?2;

-- name: GetFaceClusterByFaceID :one
SELECT fc.* FROM face_clusters fc
JOIN face_cluster_members fcm ON fc.cluster_id = fcm.cluster_id
WHERE fcm.face_id = ?1;
