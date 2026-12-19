-- The static statements of agent/compose that sqlc compiles (DESIGN 6.3, "The
-- agent's reads and writes", amendment 551), each under the old query's name
-- and text. The old library's blocks that read a JSON array of identifiers
-- through json_each stay in the Go of this package under
-- `sqlc:unsupported json_each` (amendments 484, 498).

-- name: AgentLookupPeople :many
-- lookup_people entity resolver: named face clusters matching a name query
-- (legacy: agent_tools.sql AgentLookupPeople).
-- param user_id: int64
-- param name_query: *string
-- param limit: int64
SELECT
    fc.cluster_id,
    fc.cluster_name AS name,
    COUNT(DISTINCT fi.asset_id) AS asset_count
FROM face_clusters fc
JOIN face_cluster_members fcm ON fcm.cluster_id = fc.cluster_id
JOIN face_items fi ON fi.id = fcm.face_id
JOIN assets a ON a.asset_id = fi.asset_id
WHERE fc.cluster_name IS NOT NULL
  AND fc.owner_id = sqlc.arg(user_id)
  AND a.owner_id = sqlc.arg(user_id)
  AND a.lifecycle_state = 'active'
  AND fc.cluster_name <> ''
  AND (sqlc.narg(name_query) IS NULL OR fc.cluster_name LIKE '%' || sqlc.narg(name_query) || '%')
GROUP BY fc.cluster_id, fc.cluster_name
ORDER BY asset_count DESC
LIMIT sqlc.arg(limit);

-- name: AgentLookupAlbums :many
-- lookup_albums entity resolver: albums matching a title query (legacy:
-- agent_tools.sql AgentLookupAlbums).
-- param user_id: int64
-- param title_query: *string
-- param limit: int64
SELECT
    al.album_id,
    al.album_name AS title,
    COUNT(DISTINCT a.asset_id) AS asset_count
FROM albums al
LEFT JOIN album_assets aa ON aa.album_id = al.album_id
LEFT JOIN assets a ON a.asset_id = aa.asset_id
    AND a.owner_id = sqlc.arg(user_id)
    AND a.lifecycle_state = 'active'
WHERE al.user_id = sqlc.arg(user_id)
  AND (sqlc.narg(title_query) IS NULL OR al.album_name LIKE '%' || sqlc.narg(title_query) || '%')
GROUP BY al.album_id, al.album_name
ORDER BY asset_count DESC
LIMIT sqlc.arg(limit);

-- name: AgentLookupEvents :many
-- lookup_events entity resolver: the owner's active Events whose title
-- override matches, newest first, with their media item counts (legacy:
-- events.sql:1 AgentLookupEvents).
-- param owner_id: int64
-- param title_query: *string
-- param limit: int64
-- column start_at: int64
-- column end_at: int64
SELECT e.event_id,e.start_at,e.end_at,e.title_override,count(emi.media_item_id) AS media_count
FROM events e
JOIN event_media_items emi ON emi.event_id=e.event_id AND emi.owner_id=e.owner_id
WHERE e.owner_id=sqlc.arg(owner_id) AND e.status='active'
  AND (sqlc.narg(title_query) IS NULL OR e.title_override LIKE '%' || sqlc.narg(title_query) || '%')
GROUP BY e.event_id
ORDER BY e.start_at DESC,e.event_id DESC
LIMIT sqlc.arg(limit);

-- name: LookupAgentMusicPlaylists :many
-- lookup_music_playlists: the owner's playlists whose title contains the
-- query, by lower-cased title then id, at most 20 (legacy: music.sql:594).
-- param owner_id: int64
-- param query: string
SELECT playlist_id, title, revision FROM music_playlists
WHERE owner_id = sqlc.arg(owner_id) AND title LIKE '%' || sqlc.arg(query) || '%'
ORDER BY lower(title), playlist_id LIMIT 20;
