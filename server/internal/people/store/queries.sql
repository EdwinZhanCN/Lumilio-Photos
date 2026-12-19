-- name: SetFence :exec
-- The first transaction of a rebuild sets the fence naming it, replacing
-- whatever fence there is (RebuildFence.Set).
INSERT INTO people_rebuild_fence (slot, rebuild_id, set_at) VALUES (1, ?1, ?2)
			ON CONFLICT (slot) DO UPDATE SET rebuild_id = excluded.rebuild_id, set_at = excluded.set_at;

-- name: ClearFence :execrows
-- The keyed clear: the row goes only while it still names the rebuild
-- (amendments 013, 564: keyed by the rebuild id alone). RebuildFence.Clear and
-- the stale fence an apply removes.
DELETE FROM people_rebuild_fence WHERE slot = 1 AND rebuild_id = ?1;

-- name: ClearAllFences :execrows
-- Startup step 6: whatever fence a dead process left.
DELETE FROM people_rebuild_fence;

-- name: GetFence :one
SELECT rebuild_id FROM people_rebuild_fence WHERE slot = 1;

-- name: SelectCluster :one
-- A person row as the old authorizePerson read it (service.go:650-659), of an
-- owner the scope sees (owner_id NULL: every owner).
-- param owner_id: *int64
SELECT fc.cluster_id, fc.owner_id, fc.cluster_name, fc.representative_face_id, fc.confidence_score, fc.is_confirmed, fc.is_hidden FROM face_clusters fc
		WHERE fc.cluster_id = sqlc.arg(cluster_id) AND (sqlc.arg(owner_id) IS NULL OR fc.owner_id = sqlc.arg(owner_id));

-- name: CountFace :one
SELECT count(*) AS faces FROM face_items WHERE id = ?1;

-- name: FaceExists :one
-- GetFaceItemByID as the rebuild's publish re-reads it (faces_00.sql:34-36,
-- recognition.go:207; DESIGN 6.6, amendment 564): the face row by id whatever
-- its Asset's lifecycle state, of an owner the scope sees (owner_id NULL:
-- every owner).
-- param owner_id: *int64
SELECT count(*) AS faces FROM face_items fi JOIN assets a ON a.asset_id = fi.asset_id
		WHERE fi.id = sqlc.arg(face_id) AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id));

-- name: MembershipOfFace :one
SELECT cluster_id, is_manual FROM face_cluster_members WHERE face_id = ?1;

-- name: SelectFaceForCorrection :one
-- GetFaceForCorrectionScoped: the face on an active Asset of an owner the
-- scope sees, with a Repository.
-- param owner_id: *int64
SELECT fi.id, fi.asset_id, fi.confidence, a.owner_id
		FROM face_items fi JOIN assets a ON a.asset_id = fi.asset_id
		WHERE fi.id = sqlc.arg(face_id) AND a.lifecycle_state = 'active' AND fi.repository_id IS NOT NULL
			AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id));

-- name: FaceOwner :one
-- The owner of a face's Asset (Members.Assign).
SELECT a.owner_id FROM face_items fi JOIN assets a ON a.asset_id = fi.asset_id WHERE fi.id = ?1;

-- name: UpsertMember :exec
-- AssignFaceClusterMemberExclusive: a face is in at most one person; a face
-- already a member moves, its scores kept at the larger and its manual flag
-- kept.
INSERT INTO face_cluster_members (cluster_id, face_id, similarity_score, confidence, is_manual, created_at)
		VALUES (?1, ?2, ?3, ?4, ?5, ?6)
		ON CONFLICT (face_id) DO UPDATE SET
			cluster_id = excluded.cluster_id,
			similarity_score = max(face_cluster_members.similarity_score, excluded.similarity_score),
			confidence = max(face_cluster_members.confidence, excluded.confidence),
			is_manual = face_cluster_members.is_manual OR excluded.is_manual;

-- name: AbsorbMembers :exec
-- Every member of a merged source becomes a manual member of the target
-- (MoveClusterMembersToClusterManual).
UPDATE face_cluster_members SET cluster_id = sqlc.arg(target), is_manual = 1 WHERE cluster_id = sqlc.arg(source);

-- name: DeleteMember :exec
DELETE FROM face_cluster_members WHERE cluster_id = ?1 AND face_id = ?2;

-- name: ResetMembers :many
-- The memberships of faces of the scope's owners (in a Repository, when
-- given) a rebuild's reset reads (clustering.go:63-86).
-- param repository_id: *string
-- param owner_id: *int64
SELECT fcm.face_id, fcm.is_manual
			FROM face_cluster_members fcm
			JOIN face_items fi ON fi.id = fcm.face_id
			JOIN assets a ON a.asset_id = fi.asset_id
			WHERE (sqlc.arg(repository_id) IS NULL OR EXISTS (
				SELECT 1 FROM active_asset_occurrences occurrence
				WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)))
			AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id));

-- name: Assignments :many
-- GetFaceClusterAssignmentsForScope.
-- param repository_id: *string
-- param owner_id: *int64
SELECT fcm.face_id, fcm.cluster_id, fcm.is_manual
			FROM face_cluster_members fcm
			JOIN face_items fi ON fi.id = fcm.face_id
			JOIN assets a ON a.asset_id = fi.asset_id
			WHERE (sqlc.arg(repository_id) IS NULL OR EXISTS (
				SELECT 1 FROM active_asset_occurrences occurrence
				WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)))
			AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id))
			ORDER BY fcm.face_id;

-- name: CountPeople :one
-- The count of ListPeopleScoped: the people of the scope's owners with an
-- active face in the Repository filter.
-- param include_hidden: int64
-- param owner_id: *int64
-- param repository_id: *string
SELECT COUNT(*) AS total FROM face_clusters fc
			WHERE (sqlc.arg(include_hidden) OR fc.is_hidden = 0) AND (sqlc.arg(owner_id) IS NULL OR fc.owner_id = sqlc.arg(owner_id))
			AND EXISTS (
				SELECT 1 FROM face_cluster_members fcm
				JOIN face_items fi ON fi.id = fcm.face_id
				JOIN assets a ON a.asset_id = fi.asset_id
				WHERE fcm.cluster_id = fc.cluster_id AND a.lifecycle_state = 'active'
	AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
		SELECT 1 FROM active_asset_occurrences occurrence
		WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)))
					AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id)));

-- name: ListPeople :many
-- column representative_asset_id: *string
-- ListPeopleScoped: a person with its member and asset counts over the
-- active faces in the Repository filter, and its cover face: the
-- representative when it has a crop, else the best face with one
-- (people.sql:36-110); confirmed first, then by member count, update time and
-- id, newest first.
-- param include_hidden: int64
-- param owner_id: *int64
-- param repository_id: *string
WITH scoped AS (
		SELECT fcm.cluster_id, COUNT(DISTINCT fcm.face_id) AS member_count, COUNT(DISTINCT fi.asset_id) AS asset_count
		FROM face_cluster_members fcm
		JOIN face_items fi ON fi.id = fcm.face_id
		JOIN assets a ON a.asset_id = fi.asset_id
		WHERE a.lifecycle_state = 'active'
	AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
		SELECT 1 FROM active_asset_occurrences occurrence
		WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)))
			AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id))
		GROUP BY fcm.cluster_id
	),
	rep AS (
		SELECT fi.id, fcm.cluster_id, fi.asset_id
		FROM face_items fi
		JOIN face_cluster_members fcm ON fcm.face_id = fi.id
		JOIN assets a ON a.asset_id = fi.asset_id
		WHERE fi.crop_name IS NOT NULL AND a.lifecycle_state = 'active'
	AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
		SELECT 1 FROM active_asset_occurrences occurrence
		WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)))
			AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id))
	),
	best AS (
		SELECT fcm.cluster_id, fi.id, fi.asset_id,
			ROW_NUMBER() OVER (PARTITION BY fcm.cluster_id
				ORDER BY fi.is_primary DESC, fi.confidence DESC, COALESCE(fi.face_size, 0) DESC, fi.id) AS face_rank
		FROM face_cluster_members fcm
		JOIN face_items fi ON fi.id = fcm.face_id
		JOIN assets a ON a.asset_id = fi.asset_id
		WHERE fi.crop_name IS NOT NULL AND a.lifecycle_state = 'active'
	AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
		SELECT 1 FROM active_asset_occurrences occurrence
		WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)))
			AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id))
	)
	SELECT fc.cluster_id, fc.owner_id, fc.cluster_name, fc.is_confirmed, fc.is_hidden, fc.hidden_at,
		scoped.member_count, scoped.asset_count,
		COALESCE(rep.id, best.id, 0) AS cover_face_id,
		COALESCE(rep.asset_id, best.asset_id) AS representative_asset_id,
		fc.created_at, fc.updated_at
	FROM face_clusters fc
	JOIN scoped ON scoped.cluster_id = fc.cluster_id
	LEFT JOIN rep ON rep.id = fc.representative_face_id AND rep.cluster_id = fc.cluster_id
	LEFT JOIN best ON best.cluster_id = fc.cluster_id AND best.face_rank = 1
			WHERE (sqlc.arg(include_hidden) OR fc.is_hidden = 0) AND (sqlc.arg(owner_id) IS NULL OR fc.owner_id = sqlc.arg(owner_id))
			ORDER BY fc.is_confirmed DESC, scoped.member_count DESC, fc.updated_at DESC, fc.cluster_id DESC
			LIMIT sqlc.arg(limit) OFFSET sqlc.arg(offset);

-- name: SelectPerson :one
-- column representative_asset_id: *string
-- GetPersonByIDScoped: ListPeople's person with at least one active face in
-- the Repository filter, of an owner the scope sees.
-- param owner_id: *int64
-- param repository_id: *string
WITH scoped AS (
		SELECT fcm.cluster_id, COUNT(DISTINCT fcm.face_id) AS member_count, COUNT(DISTINCT fi.asset_id) AS asset_count
		FROM face_cluster_members fcm
		JOIN face_items fi ON fi.id = fcm.face_id
		JOIN assets a ON a.asset_id = fi.asset_id
		WHERE a.lifecycle_state = 'active'
	AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
		SELECT 1 FROM active_asset_occurrences occurrence
		WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)))
			AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id))
		GROUP BY fcm.cluster_id
	),
	rep AS (
		SELECT fi.id, fcm.cluster_id, fi.asset_id
		FROM face_items fi
		JOIN face_cluster_members fcm ON fcm.face_id = fi.id
		JOIN assets a ON a.asset_id = fi.asset_id
		WHERE fi.crop_name IS NOT NULL AND a.lifecycle_state = 'active'
	AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
		SELECT 1 FROM active_asset_occurrences occurrence
		WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)))
			AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id))
	),
	best AS (
		SELECT fcm.cluster_id, fi.id, fi.asset_id,
			ROW_NUMBER() OVER (PARTITION BY fcm.cluster_id
				ORDER BY fi.is_primary DESC, fi.confidence DESC, COALESCE(fi.face_size, 0) DESC, fi.id) AS face_rank
		FROM face_cluster_members fcm
		JOIN face_items fi ON fi.id = fcm.face_id
		JOIN assets a ON a.asset_id = fi.asset_id
		WHERE fi.crop_name IS NOT NULL AND a.lifecycle_state = 'active'
	AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
		SELECT 1 FROM active_asset_occurrences occurrence
		WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)))
			AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id))
	)
	SELECT fc.cluster_id, fc.owner_id, fc.cluster_name, fc.is_confirmed, fc.is_hidden, fc.hidden_at,
		scoped.member_count, scoped.asset_count,
		COALESCE(rep.id, best.id, 0) AS cover_face_id,
		COALESCE(rep.asset_id, best.asset_id) AS representative_asset_id,
		fc.created_at, fc.updated_at
	FROM face_clusters fc
	JOIN scoped ON scoped.cluster_id = fc.cluster_id
	LEFT JOIN rep ON rep.id = fc.representative_face_id AND rep.cluster_id = fc.cluster_id
	LEFT JOIN best ON best.cluster_id = fc.cluster_id AND best.face_rank = 1
		WHERE scoped.member_count > 0 AND fc.cluster_id = sqlc.arg(cluster_id) AND (sqlc.arg(owner_id) IS NULL OR fc.owner_id = sqlc.arg(owner_id));

-- name: RenamePerson :exec
UPDATE face_clusters SET cluster_name = ?2, is_confirmed = ?3, updated_at = ?4 WHERE cluster_id = ?1;

-- name: SetPersonHidden :exec
-- hidden_at is now when hiding a shown person, NULL when showing; a repeated
-- hide (keep_hidden_at = 1) keeps it (QUESTIONS E180; amendment 562).
-- param keep_hidden_at: int64
-- param hidden_at: db.Time
UPDATE face_clusters SET is_hidden = sqlc.arg(is_hidden),
		hidden_at = CASE WHEN sqlc.arg(keep_hidden_at) = 1 THEN hidden_at ELSE sqlc.arg(hidden_at) END,
		updated_at = sqlc.arg(updated_at) WHERE cluster_id = sqlc.arg(cluster_id);

-- name: SetPersonCover :exec
UPDATE face_clusters SET representative_face_id = ?2, confidence_score = ?3, updated_at = ?4 WHERE cluster_id = ?1;

-- name: CreateCluster :execlastid
-- Recognition's new unnamed, unconfirmed cluster.
INSERT INTO face_clusters (owner_id, cluster_name, representative_face_id, confidence_score, is_confirmed, created_at, updated_at)
			VALUES (?1, NULL, ?2, ?3, 0, ?4, ?4);

-- name: DeleteCluster :exec
DELETE FROM face_clusters WHERE cluster_id = ?1;

-- name: ClusterMembers :many
-- The members of a person a refresh ranks for its representative, and a merge
-- steps (is_manual) before it moves them.
SELECT fi.id, fi.is_primary, fi.confidence, COALESCE(fi.face_size, 0) AS face_size, member.is_manual
		FROM face_cluster_members member
		JOIN face_items fi ON fi.id = member.face_id
		WHERE member.cluster_id = ?1;

-- name: RefreshCluster :exec
UPDATE face_clusters SET representative_face_id = ?2, confidence_score = ?3, member_count = ?4, updated_at = ?5
		WHERE cluster_id = ?1;

-- name: SweepClusters :many
-- The people of the scope's owners with their member counts, for a sweep.
-- param owner_id: *int64
SELECT fc.cluster_id, fc.is_confirmed, fc.is_hidden,
			(SELECT count(*) FROM face_cluster_members fcm WHERE fcm.cluster_id = fc.cluster_id) AS members
		FROM face_clusters fc WHERE (sqlc.arg(owner_id) IS NULL OR fc.owner_id = sqlc.arg(owner_id)) ORDER BY fc.cluster_id;

-- name: CountPersonFaces :one
-- The count of ListPersonFaces.
-- param owner_id: *int64
-- param repository_id: *string
SELECT COUNT(*) AS total FROM face_cluster_members fcm
			JOIN face_items fi ON fi.id = fcm.face_id
			JOIN assets a ON a.asset_id = fi.asset_id
			WHERE fcm.cluster_id = sqlc.arg(cluster_id) AND a.lifecycle_state = 'active'
	AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
		SELECT 1 FROM active_asset_occurrences occurrence
		WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id))) AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id));

-- name: PersonFaces :many
-- ListPersonFaces: the active faces of a person, primary first, then
-- confidence, size and id.
-- param owner_id: *int64
-- param repository_id: *string
SELECT fi.id, fi.asset_id, fi.confidence, fcm.is_manual, fi.crop_name IS NOT NULL AS has_crop,
				a.original_filename, a.taken_time, a.upload_time
			FROM face_cluster_members fcm
			JOIN face_items fi ON fi.id = fcm.face_id
			JOIN assets a ON a.asset_id = fi.asset_id
			WHERE fcm.cluster_id = sqlc.arg(cluster_id) AND a.lifecycle_state = 'active'
	AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
		SELECT 1 FROM active_asset_occurrences occurrence
		WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id))) AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id))
			ORDER BY fi.is_primary DESC, fi.confidence DESC, COALESCE(fi.face_size, 0) DESC, fi.id ASC
			LIMIT sqlc.arg(limit) OFFSET sqlc.arg(offset);

-- name: PersonFaceCrop :one
-- GetPersonFaceCrop: the crop of a face that is a member of the person, on an
-- active Asset, in a Repository.
-- param owner_id: *int64
-- param repository_id: *string
SELECT fi.crop_fence, fi.crop_version, fi.crop_name, fi.repository_id
			FROM face_cluster_members fcm
			JOIN face_items fi ON fi.id = fcm.face_id
			JOIN assets a ON a.asset_id = fi.asset_id
			WHERE fcm.cluster_id = sqlc.arg(cluster_id) AND fi.id = sqlc.arg(face_id) AND fi.repository_id IS NOT NULL
				AND a.lifecycle_state = 'active'
	AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
		SELECT 1 FROM active_asset_occurrences occurrence
		WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id))) AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id));

-- name: SelectMemberFace :one
-- GetPersonFaceScoped without a Repository filter.
-- param owner_id: *int64
SELECT fi.id, fi.asset_id, fi.confidence, a.owner_id
		FROM face_cluster_members fcm
		JOIN face_items fi ON fi.id = fcm.face_id
		JOIN assets a ON a.asset_id = fi.asset_id
		WHERE fcm.cluster_id = sqlc.arg(cluster_id) AND fi.id = sqlc.arg(face_id) AND a.lifecycle_state = 'active'
			AND fi.repository_id IS NOT NULL AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id));

-- name: AssetOwner :one
SELECT owner_id FROM assets WHERE asset_id = ?1;

-- name: CountActiveOccurrences :one
SELECT count(*) AS located FROM active_asset_occurrences WHERE asset_id = ?1;

-- name: DeleteFaceResult :exec
DELETE FROM face_results WHERE asset_id = ?1;

-- name: DeleteFaceItems :exec
DELETE FROM face_items WHERE asset_id = ?1;

-- name: InsertFaceResult :exec
INSERT INTO face_results (asset_id, model_id, total_faces, processing_time_ms, created_at, updated_at)
			VALUES (?1, ?2, ?3, ?4, ?5, ?5);

-- name: InsertFaceItem :execlastid
INSERT INTO face_items (asset_id, face_id, bounding_box, confidence, face_size,
					crop_fence, crop_version, crop_name, embedding, embedding_model, is_primary, pose_angles, repository_id, created_at)
				VALUES (?1, NULL, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13);

-- name: ManualAssignmentsOfAsset :many
-- ListManualFaceAssignmentsForAsset: a user's manual assignments on the
-- Asset's faces with the face boxes, before a re-detection replaces them.
SELECT m.cluster_id, f.bounding_box FROM face_cluster_members m
		JOIN face_items f ON f.id = m.face_id
		WHERE f.asset_id = ?1 AND m.is_manual = 1 ORDER BY m.cluster_id, f.id;

-- name: AssetFaceMemberships :many
-- The faces of an Asset with their memberships, which a re-detection steps
-- before it deletes them.
SELECT fi.id, fcm.face_id IS NOT NULL AS is_member, COALESCE(fcm.is_manual, 0) AS is_manual
		FROM face_items fi LEFT JOIN face_cluster_members fcm ON fcm.face_id = fi.id
		WHERE fi.asset_id = ?1 ORDER BY fi.id;

-- name: SelectClustersOfAsset :many
SELECT DISTINCT m.cluster_id FROM face_cluster_members m JOIN face_items f ON f.id = m.face_id
		WHERE f.asset_id = ?1 ORDER BY m.cluster_id;

-- name: FacesOfAsset :many
-- GetFaceItemsByAsset: primary first, then by confidence.
-- param owner_id: *int64
SELECT fi.id, fi.bounding_box, fi.confidence, fi.is_primary, COALESCE(fi.face_size, 0) AS face_size,
				fi.crop_name IS NOT NULL AS has_crop, COALESCE(fcm.cluster_id, 0) AS cluster_id
			FROM face_items fi
			JOIN assets a ON a.asset_id = fi.asset_id
			LEFT JOIN face_cluster_members fcm ON fcm.face_id = fi.id
			WHERE fi.asset_id = sqlc.arg(asset_id) AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id))
			ORDER BY fi.is_primary DESC, fi.confidence DESC, fi.id;

-- name: FaceHighWater :one
-- column high_water: int64
SELECT COALESCE(MAX(id), 0) AS high_water FROM face_items;

-- name: FaceVectors :many
-- The read behind ListFaceNeighbors, ListFaceItemsAfter and
-- GetNearestAssignedFaceCluster, in id order; LIMIT -1 is no limit.
-- param exclude_asset: *string
-- param space: string
-- param min_conf: float64
-- param min_size: int64
-- param clustered: int64
SELECT fi.id, fi.confidence, COALESCE(fi.face_size, 0) AS face_size, fi.embedding, COALESCE(fcm.cluster_id, 0) AS cluster_id
			FROM face_items fi
			JOIN assets a ON a.asset_id = fi.asset_id
			LEFT JOIN face_cluster_members fcm ON fcm.face_id = fi.id
			WHERE fi.id > sqlc.arg(after) AND fi.id != sqlc.arg(exclude) AND (sqlc.arg(exclude_asset) IS NULL OR fi.asset_id != sqlc.arg(exclude_asset))
				AND a.lifecycle_state = 'active' AND a.owner_id = sqlc.arg(owner_id)
				AND COALESCE(fi.embedding_model, '') = sqlc.arg(space)
				AND fi.embedding IS NOT NULL AND fi.confidence >= sqlc.arg(min_conf) AND COALESCE(fi.face_size, 0) >= sqlc.arg(min_size)
				AND (sqlc.arg(clustered) = 0 OR fcm.cluster_id IS NOT NULL)
			ORDER BY fi.id ASC LIMIT sqlc.arg(limit);

-- name: Candidates :many
-- GetFaceClusteringCandidates: the embedded faces of active Assets of the
-- scope's owners that have an active file in a Repository, in the old order
-- (Repository, owner, space, confidence, size, id).
-- param repository_id: *string
-- param owner_id: *int64
-- param min_conf: float64
-- param min_size: int64
SELECT fi.id, a.owner_id, COALESCE(fi.embedding_model, '') AS space
			FROM face_items fi
			JOIN assets a ON a.asset_id = fi.asset_id
			JOIN (SELECT asset_id, MIN(repository_id) AS repository_id FROM active_asset_occurrences
				WHERE sqlc.arg(repository_id) IS NULL OR repository_id = sqlc.arg(repository_id) GROUP BY asset_id) occurrence ON occurrence.asset_id = a.asset_id
			WHERE a.lifecycle_state = 'active' AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id))
				AND fi.embedding IS NOT NULL AND fi.confidence >= sqlc.arg(min_conf) AND COALESCE(fi.face_size, 0) >= sqlc.arg(min_size)
			ORDER BY occurrence.repository_id, a.owner_id, fi.embedding_model IS NOT NULL, fi.embedding_model,
				fi.confidence DESC, COALESCE(fi.face_size, 0) DESC, fi.id;

-- name: UnclusteredFaces :many
-- GetUnclusteredFacesInScope: the embedded faces of active Assets of one
-- owner and space that are in no person, best first.
-- param repository_id: *string
-- param space: string
-- param min_conf: float64
-- param min_size: int64
SELECT fi.id, fi.confidence, COALESCE(fi.face_size, 0) AS face_size, fi.embedding, 0 AS cluster_id
			FROM face_items fi
			JOIN assets a ON a.asset_id = fi.asset_id
			LEFT JOIN face_cluster_members fcm ON fi.id = fcm.face_id
			WHERE fcm.face_id IS NULL AND a.lifecycle_state = 'active'
				AND (sqlc.arg(repository_id) IS NULL OR EXISTS (SELECT 1 FROM active_asset_occurrences occurrence
					WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)))
				AND a.owner_id = sqlc.arg(owner_id) AND COALESCE(fi.embedding_model, '') = sqlc.arg(space)
				AND fi.embedding IS NOT NULL AND fi.confidence >= sqlc.arg(min_conf) AND COALESCE(fi.face_size, 0) >= sqlc.arg(min_size)
			ORDER BY fi.confidence DESC, COALESCE(fi.face_size, 0) DESC, fi.id ASC;
