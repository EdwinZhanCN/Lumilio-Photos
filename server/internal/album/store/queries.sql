-- The static statements of the album store (DESIGN 6.2, amendment 482). Each
-- block is named after the store function that runs it. An owner_id parameter
-- is the owner filter a scope binds (ownerArg): NULL for every owner, the
-- user's id for one; a repository_id parameter is the Repository a read is
-- narrowed to, NULL for none.

-- name: AlbumOwner :one
-- The owner of an album, unscoped (OwnerOf; legacy: api/assets/albums.go:456-468).
SELECT user_id FROM albums WHERE album_id = ?1;

-- name: GetAlbum :one
-- An album the scope sees (get; legacy GetAlbumByID).
-- param owner_id: *int64
SELECT album_id, user_id, album_name, created_at, updated_at, description, cover_asset_id, album_type
	FROM albums WHERE album_id = sqlc.arg(album_id) AND (sqlc.arg(owner_id) IS NULL OR user_id = sqlc.arg(owner_id));

-- name: AlbumSummary :one
-- An album the scope sees with the count of its active Assets and the Asset
-- its cover shows, narrowed to a Repository (Summary; legacy: albums.sql
-- GetAlbumByIDScoped).
-- param repository_id: *string
-- param owner_id: *int64
-- column asset_count: int64
-- column display_cover_asset_id: *string
SELECT al.album_id, al.user_id, al.album_name, al.created_at, al.updated_at, al.description, al.cover_asset_id, al.album_type,
  (
    SELECT COUNT(*)
    FROM album_assets aa_count
    JOIN assets a_count ON a_count.asset_id = aa_count.asset_id
    WHERE aa_count.album_id = al.album_id
      AND a_count.lifecycle_state = 'active'
      AND (
        sqlc.arg(repository_id) IS NULL
        OR EXISTS (SELECT 1 FROM active_asset_occurrences occurrence
          WHERE occurrence.asset_id = a_count.asset_id
            AND occurrence.repository_id = sqlc.arg(repository_id))
      )
  ) AS asset_count,
  COALESCE(
    (
      SELECT a_cover.asset_id
      FROM assets a_cover
      WHERE a_cover.asset_id = al.cover_asset_id
        AND a_cover.lifecycle_state = 'active'
        AND (
          sqlc.arg(repository_id) IS NULL
          OR EXISTS (SELECT 1 FROM active_asset_occurrences occurrence
            WHERE occurrence.asset_id = a_cover.asset_id
              AND occurrence.repository_id = sqlc.arg(repository_id))
        )
      LIMIT 1
    ),
    (
      SELECT aa_cover.asset_id
      FROM album_assets aa_cover
      JOIN assets a_scope ON a_scope.asset_id = aa_cover.asset_id
      WHERE aa_cover.album_id = al.album_id
        AND a_scope.lifecycle_state = 'active'
        AND (
          sqlc.arg(repository_id) IS NULL
          OR EXISTS (SELECT 1 FROM active_asset_occurrences occurrence
            WHERE occurrence.asset_id = a_scope.asset_id
              AND occurrence.repository_id = sqlc.arg(repository_id))
        )
      ORDER BY aa_cover.position IS NULL, aa_cover.position, aa_cover.added_time, aa_cover.asset_id
      LIMIT 1
    )
  ) AS display_cover_asset_id
FROM albums al
WHERE al.album_id = sqlc.arg(album_id) AND (sqlc.arg(owner_id) IS NULL OR al.user_id = sqlc.arg(owner_id));

-- name: CountAlbums :one
-- The albums of a user, those that have an active Asset present in the
-- Repository or whose chosen cover is one when one is named (List; legacy:
-- CountAlbumsByUserScoped).
-- param repository_id: *string
-- column total: int64
SELECT COUNT(*) AS total FROM albums al
WHERE al.user_id = sqlc.arg(user_id) AND (
      sqlc.arg(repository_id) IS NULL
      OR EXISTS (
        SELECT 1
        FROM album_assets aa_exists
        JOIN assets a_exists ON a_exists.asset_id = aa_exists.asset_id
        WHERE aa_exists.album_id = al.album_id
          AND a_exists.lifecycle_state = 'active'
          AND EXISTS (SELECT 1 FROM active_asset_occurrences occurrence
            WHERE occurrence.asset_id = a_exists.asset_id
              AND occurrence.repository_id = sqlc.arg(repository_id))
      )
      OR EXISTS (
        SELECT 1
        FROM assets a_cover_exists
        WHERE a_cover_exists.asset_id = al.cover_asset_id
          AND a_cover_exists.lifecycle_state = 'active'
          AND EXISTS (SELECT 1 FROM active_asset_occurrences occurrence
            WHERE occurrence.asset_id = a_cover_exists.asset_id
              AND occurrence.repository_id = sqlc.arg(repository_id))
      )
    );

-- name: ListAlbums :many
-- A page of those albums, newest first, each with its summary (List; legacy:
-- GetAlbumsByUserScoped).
-- param repository_id: *string
-- param limit: int64
-- param offset: int64
-- column asset_count: int64
-- column display_cover_asset_id: *string
WITH page_albums AS (
  SELECT al.album_id, al.created_at
  FROM albums al
  WHERE al.user_id = sqlc.arg(user_id) AND (
      sqlc.arg(repository_id) IS NULL
      OR EXISTS (
        SELECT 1
        FROM album_assets aa_exists
        JOIN assets a_exists ON a_exists.asset_id = aa_exists.asset_id
        WHERE aa_exists.album_id = al.album_id
          AND a_exists.lifecycle_state = 'active'
          AND EXISTS (SELECT 1 FROM active_asset_occurrences occurrence
            WHERE occurrence.asset_id = a_exists.asset_id
              AND occurrence.repository_id = sqlc.arg(repository_id))
      )
      OR EXISTS (
        SELECT 1
        FROM assets a_cover_exists
        WHERE a_cover_exists.asset_id = al.cover_asset_id
          AND a_cover_exists.lifecycle_state = 'active'
          AND EXISTS (SELECT 1 FROM active_asset_occurrences occurrence
            WHERE occurrence.asset_id = a_cover_exists.asset_id
              AND occurrence.repository_id = sqlc.arg(repository_id))
      )
    )
  ORDER BY al.created_at DESC, al.album_id DESC
  LIMIT sqlc.arg(limit) OFFSET sqlc.arg(offset)
)
SELECT al.album_id, al.user_id, al.album_name, al.created_at, al.updated_at, al.description, al.cover_asset_id, al.album_type,
  (
    SELECT COUNT(*)
    FROM album_assets aa_count
    JOIN assets a_count ON a_count.asset_id = aa_count.asset_id
    WHERE aa_count.album_id = al.album_id
      AND a_count.lifecycle_state = 'active'
      AND (
        sqlc.arg(repository_id) IS NULL
        OR EXISTS (SELECT 1 FROM active_asset_occurrences occurrence
          WHERE occurrence.asset_id = a_count.asset_id
            AND occurrence.repository_id = sqlc.arg(repository_id))
      )
  ) AS asset_count,
  COALESCE(
    (
      SELECT a_cover.asset_id
      FROM assets a_cover
      WHERE a_cover.asset_id = al.cover_asset_id
        AND a_cover.lifecycle_state = 'active'
        AND (
          sqlc.arg(repository_id) IS NULL
          OR EXISTS (SELECT 1 FROM active_asset_occurrences occurrence
            WHERE occurrence.asset_id = a_cover.asset_id
              AND occurrence.repository_id = sqlc.arg(repository_id))
        )
      LIMIT 1
    ),
    (
      SELECT aa_cover.asset_id
      FROM album_assets aa_cover
      JOIN assets a_scope ON a_scope.asset_id = aa_cover.asset_id
      WHERE aa_cover.album_id = al.album_id
        AND a_scope.lifecycle_state = 'active'
        AND (
          sqlc.arg(repository_id) IS NULL
          OR EXISTS (SELECT 1 FROM active_asset_occurrences occurrence
            WHERE occurrence.asset_id = a_scope.asset_id
              AND occurrence.repository_id = sqlc.arg(repository_id))
        )
      ORDER BY aa_cover.position IS NULL, aa_cover.position, aa_cover.added_time, aa_cover.asset_id
      LIMIT 1
    )
  ) AS display_cover_asset_id
FROM page_albums p
JOIN albums al ON al.album_id = p.album_id
ORDER BY p.created_at DESC, p.album_id DESC;

-- name: CoverExists :one
-- The foreign key of albums.cover_asset_id, asked before a create or an
-- update writes it (coverExists): any Asset in any lifecycle state.
SELECT 1 AS present FROM assets WHERE asset_id = ?1;

-- name: CreateAlbum :one
-- A new album of its owner (Create; legacy: albums.sql CreateAlbum); created_at
-- and updated_at are the same instant.
-- param description: *string
-- param cover_asset_id: *string
INSERT INTO albums (user_id, album_name, description, cover_asset_id, album_type, created_at, updated_at)
	VALUES (sqlc.arg(user_id), sqlc.arg(album_name), sqlc.arg(description), sqlc.arg(cover_asset_id), sqlc.arg(album_type), sqlc.arg(created_at), sqlc.arg(created_at))
	RETURNING album_id;

-- name: UpdateAlbum :execrows
-- The patched row of an album (Update; legacy: albums.sql UpdateAlbum).
-- param description: *string
-- param cover_asset_id: *string
UPDATE albums SET album_name = sqlc.arg(album_name), description = sqlc.arg(description), cover_asset_id = sqlc.arg(cover_asset_id),
	album_type = sqlc.arg(album_type), updated_at = sqlc.arg(updated_at)
	WHERE album_id = sqlc.arg(album_id);

-- name: CountActiveMembers :one
-- The active Assets of an album, after its update (Update).
-- column members: int64
SELECT COUNT(*) AS members FROM album_assets aa JOIN assets a ON aa.asset_id = a.asset_id
	WHERE aa.album_id = ?1 AND a.lifecycle_state = 'active';

-- name: LeavingBio :many
-- The Assets of an album that are in no other bio album, in asset order
-- (leavingBio; legacy: species.sql DeleteSpeciesPredictionsLeavingBioAlbum's
-- selection, DESIGN 6.3). The NOT EXISTS is written 0 = EXISTS: sqlc v1.30.0
-- drops a parameter inside NOT EXISTS (amendment 498).
SELECT aa.asset_id FROM album_assets aa
	WHERE aa.album_id = sqlc.arg(album_id)
	  AND 0 = EXISTS (SELECT 1 FROM album_assets other JOIN albums al ON al.album_id = other.album_id
		WHERE other.asset_id = aa.asset_id AND other.album_id <> sqlc.arg(album_id) AND al.album_type = 'bio')
	ORDER BY aa.asset_id;

-- name: DeleteAlbum :exec
-- An album, and its memberships with it (Delete; CASCADE).
DELETE FROM albums WHERE album_id = ?1;

-- name: AlbumMembers :many
-- The active Assets of an album in position then added-time order, narrowed
-- to a Repository (Members; legacy: GetAlbumAssetsScoped; the asset id breaks
-- a tie the old query left to chance).
-- param repository_id: *string
SELECT a.asset_id, a.owner_id, a.content_id, a.type, a.original_filename, a.mime_type, a.width, a.height, a.duration,
	a.upload_time, a.taken_time, a.capture_offset_minutes, a.lifecycle_state, a.specific_metadata, a.rating, a.liked, a.status,
	a.gps_latitude, a.gps_longitude, a.colors, aa.position, aa.added_time
	FROM assets a
	JOIN album_assets aa ON a.asset_id = aa.asset_id
	WHERE aa.album_id = sqlc.arg(album_id)
	  AND a.lifecycle_state = 'active'
	  AND (sqlc.arg(repository_id) IS NULL OR EXISTS (SELECT 1 FROM active_asset_occurrences occurrence
		WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)))
	ORDER BY aa.position ASC, aa.added_time ASC, aa.asset_id ASC;

-- name: AddMember :exec
-- An Asset put in an album at a position; a member stays where it was (Add;
-- legacy: assets_00.sql AddAssetToAlbum).
INSERT INTO album_assets (asset_id, album_id, position, added_time) VALUES (?1, ?2, ?3, ?4)
	ON CONFLICT (asset_id, album_id) DO NOTHING;

-- name: RemoveMember :exec
-- A membership removed, whether or not there was one (Remove).
DELETE FROM album_assets WHERE asset_id = ?1 AND album_id = ?2;

-- name: MoveMember :exec
-- The position of an Asset in an album (Move; legacy UpdateAssetPositionInAlbum).
UPDATE album_assets SET position = sqlc.arg(position) WHERE album_id = sqlc.arg(album_id) AND asset_id = sqlc.arg(asset_id);

-- name: AlbumsOfAsset :many
-- The albums an Asset is in that the scope sees, by name (OfAsset; legacy
-- GetAssetAlbums; the album id breaks a tie the old query left to chance).
-- param owner_id: *int64
SELECT al.album_id, al.user_id, al.album_name, al.created_at, al.updated_at, al.description, al.cover_asset_id, al.album_type,
	aa.position, aa.added_time
	FROM albums al JOIN album_assets aa ON al.album_id = aa.album_id
	WHERE aa.asset_id = sqlc.arg(asset_id) AND (sqlc.arg(owner_id) IS NULL OR al.user_id = sqlc.arg(owner_id))
	ORDER BY al.album_name ASC, al.album_id ASC;

-- name: InBioAlbum :one
-- Whether an Asset is a member of an album of type bio (inBioAlbum; legacy:
-- species.sql:14-22 IsAssetInBioAlbum).
-- column in_bio: int64
SELECT EXISTS (
	SELECT 1 FROM album_assets aa JOIN albums al ON al.album_id = aa.album_id
	WHERE aa.asset_id = ?1 AND al.album_type = 'bio') AS in_bio;

-- name: BioCandidates :many
-- The active photos of a bio album that have no species prediction, in album
-- order (BioCandidates; legacy ListBioAlbumAssetsMissingSpeciesPredictions).
SELECT a.asset_id, a.content_id
	FROM album_assets aa
	JOIN albums al ON al.album_id = aa.album_id
	JOIN assets a ON a.asset_id = aa.asset_id
	WHERE aa.album_id = ?1
	  AND al.album_type = 'bio'
	  AND a.type = 'PHOTO'
	  AND a.lifecycle_state = 'active'
	  AND NOT EXISTS (SELECT 1 FROM species_predictions sp WHERE sp.asset_id = a.asset_id)
	ORDER BY aa.position ASC, aa.added_time ASC, aa.asset_id ASC;

-- name: EnrichCandidate :one
-- An Asset in any lifecycle state with its content, type and owner
-- (EnrichCandidate; legacy GetAssetByIDAny).
SELECT content_id, type, owner_id FROM assets WHERE asset_id = ?1;

-- name: CopyMemberships :exec
-- Every membership of a source Asset copied onto a target, a membership the
-- target already has left as it is (CopyMemberships; legacy
-- repository_scan_index.sql:206-210 CopyAssetAlbumMemberships).
INSERT OR IGNORE INTO album_assets (album_id, asset_id, position, added_time)
	SELECT src.album_id, sqlc.arg(target_asset_id), src.position, src.added_time FROM album_assets src WHERE src.asset_id = sqlc.arg(source_asset_id);

-- name: CountActiveAssetsOfOwner :one
-- A user's active Assets (ListUsers; legacy: users.sql ListUsersWithStats).
-- column assets: int64
SELECT COUNT(*) AS assets FROM assets WHERE owner_id = ?1 AND lifecycle_state = 'active';

-- name: CountAlbumsOfUser :one
-- Every album of a user (ListUsers; legacy: users.sql ListUsersWithStats).
-- column albums: int64
SELECT COUNT(*) AS albums FROM albums WHERE user_id = ?1;
