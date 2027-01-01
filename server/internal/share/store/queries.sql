-- The static statements of the share store (DESIGN 6.2, amendment 482).
-- Each block is named after the store function that runs it.

-- name: OwnedLink :one
-- A link of an owner (owned, Get, RecordView, and the read after each write).
SELECT share_id, owner_id, token_seed, password_hash, title, description, source_kind, source_ref, asset_ids, asset_count,
	allow_download, include_originals, status, expires_at, created_at, updated_at, revoked_at, last_viewed_at, view_count
	FROM share_links WHERE share_id = ?1 AND owner_id = ?2;

-- name: TokenLink :one
-- The link of a token's hash (byToken), whatever its owner.
SELECT share_id, owner_id, token_seed, password_hash, title, description, source_kind, source_ref, asset_ids, asset_count,
	allow_download, include_originals, status, expires_at, created_at, updated_at, revoked_at, last_viewed_at, view_count
	FROM share_links WHERE token_hash = ?1;

-- name: Sharer :one
-- The display name of a link's owner (Resolve), '' when they set none: a new
-- account's is its username, which is half of what signs its owner in.
-- column name: string
SELECT CASE WHEN lower(display_name) = lower(username) THEN '' ELSE display_name END AS name FROM users WHERE user_id = ?1;

-- name: ListLinks :many
-- The owner's links, newest first (List).
SELECT share_id, owner_id, token_seed, password_hash, title, description, source_kind, source_ref, asset_ids, asset_count,
	allow_download, include_originals, status, expires_at, created_at, updated_at, revoked_at, last_viewed_at, view_count
	FROM share_links WHERE owner_id = ?1 ORDER BY created_at DESC, share_id;

-- name: CreateLink :exec
-- A new active link (Create); created_at and updated_at are the same instant.
INSERT INTO share_links (share_id, owner_id, token_hash, token_seed, password_hash, title, description, source_kind, source_ref,
		asset_ids, asset_count, allow_download, include_originals, status, expires_at, created_at, updated_at)
	VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13, 'active', ?14, ?15, ?15);

-- name: RecordView :exec
-- One view of a link (RecordView).
UPDATE share_links SET view_count = view_count + 1, last_viewed_at = ?3 WHERE share_id = ?1 AND owner_id = ?2;

-- name: UpdateSettings :exec
-- The title, description and flags of a link (Patch, event UpdateSettings).
UPDATE share_links SET title = ?3, description = ?4, allow_download = ?5, include_originals = ?6, updated_at = ?7
	WHERE share_id = ?1 AND owner_id = ?2;

-- name: ExtendLink :exec
-- The expiry of a link (Patch, event Extend).
UPDATE share_links SET expires_at = ?3, updated_at = ?4 WHERE share_id = ?1 AND owner_id = ?2;

-- name: RevokeLink :exec
-- A link revoked (Revoke): the first revocation's instant is kept.
UPDATE share_links SET status = 'revoked', revoked_at = COALESCE(revoked_at, ?3), updated_at = ?3 WHERE share_id = ?1 AND owner_id = ?2;

-- name: DeleteLink :exec
-- A revoked or expired link removed (Delete).
DELETE FROM share_links WHERE share_id = ?1 AND owner_id = ?2;
