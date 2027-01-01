-- name: AutomaticCover :one
-- The automatic cover of an album: the first of the owner's active tracks of
-- the album with a medium thumbnail, by disc (none is 1), track (none is 0)
-- and track id (legacy: GetMusicAlbumAutomaticCover, music.sql:552-560).
-- param album_id: string
-- param owner_id: int64
SELECT a.asset_id
FROM music_tracks mt
JOIN assets a ON a.asset_id = mt.track_id AND a.lifecycle_state = 'active'
JOIN thumbnails thumb ON thumb.asset_id = a.asset_id AND thumb.size = 'medium'
WHERE mt.album_id = sqlc.arg(album_id) AND mt.owner_id = sqlc.arg(owner_id)
  AND a.owner_id = sqlc.arg(owner_id)
ORDER BY COALESCE(mt.disc_number, 1), COALESCE(mt.track_number, 0), mt.track_id
LIMIT 1;

-- name: PlaylistPage :many
-- A page of the owner's playlists, newest change first, each with the number
-- of its entries and its cover: the first entry by position and entry id whose
-- track is an active AUDIO Asset of the owner with a medium thumbnail, the
-- empty text for none (legacy: ListMusicPlaylists, music.sql:392-407). The
-- duration adds up the tracks that are there to play; NULL while one of them
-- has none recorded.
-- column duration: *float64
-- param owner_id: int64
-- param limit: int64
-- param offset: int64
SELECT p.playlist_id, p.owner_id, p.title, p.description, p.revision,
       p.created_at, p.updated_at, COUNT(pe.entry_id) AS entry_count,
       CASE WHEN SUM(a.asset_id IS NOT NULL AND a.duration IS NULL) > 0 THEN NULL ELSE COALESCE(SUM(a.duration), 0.0) END AS duration,
       CAST(COALESCE((SELECT ce.track_id FROM music_playlist_entries ce
         JOIN music_tracks ct ON ct.track_id = ce.track_id AND ct.owner_id = p.owner_id
         JOIN assets ca ON ca.asset_id = ct.track_id AND ca.lifecycle_state = 'active'
           AND ca.owner_id = p.owner_id AND ca.type = 'AUDIO'
         WHERE ce.playlist_id = p.playlist_id AND EXISTS (
           SELECT 1 FROM thumbnails th WHERE th.asset_id = ce.track_id AND th.size = 'medium'
         ) ORDER BY ce.position, ce.entry_id LIMIT 1), '') AS TEXT) AS cover_asset_id
FROM music_playlists p
LEFT JOIN music_playlist_entries pe ON pe.playlist_id = p.playlist_id
LEFT JOIN assets a ON a.asset_id = pe.track_id AND a.owner_id = p.owner_id AND a.lifecycle_state = 'active'
WHERE p.owner_id = sqlc.arg(owner_id)
GROUP BY p.playlist_id
ORDER BY p.updated_at DESC, p.playlist_id
LIMIT sqlc.arg(limit) OFFSET sqlc.arg(offset);

-- name: CountPlaylists :one
-- The number of the owner's playlists (legacy: CountMusicPlaylists,
-- music.sql:409-410).
-- param owner_id: int64
SELECT COUNT(*) AS total FROM music_playlists WHERE owner_id = sqlc.arg(owner_id);

-- name: SelectPlaylist :one
-- One playlist of the owner with the number of its entries and its cover, as
-- PlaylistPage derives it (legacy: GetMusicPlaylist, music.sql:412-426), and
-- its duration.
-- column duration: *float64
-- param playlist_id: string
-- param owner_id: int64
SELECT p.playlist_id, p.owner_id, p.title, p.description, p.revision,
       p.created_at, p.updated_at, COUNT(pe.entry_id) AS entry_count,
       CASE WHEN SUM(a.asset_id IS NOT NULL AND a.duration IS NULL) > 0 THEN NULL ELSE COALESCE(SUM(a.duration), 0.0) END AS duration,
       CAST(COALESCE((SELECT ce.track_id FROM music_playlist_entries ce
         JOIN music_tracks ct ON ct.track_id = ce.track_id AND ct.owner_id = p.owner_id
         JOIN assets ca ON ca.asset_id = ct.track_id AND ca.lifecycle_state = 'active'
           AND ca.owner_id = p.owner_id AND ca.type = 'AUDIO'
         WHERE ce.playlist_id = p.playlist_id AND EXISTS (
           SELECT 1 FROM thumbnails th WHERE th.asset_id = ce.track_id AND th.size = 'medium'
         ) ORDER BY ce.position, ce.entry_id LIMIT 1), '') AS TEXT) AS cover_asset_id
FROM music_playlists p
LEFT JOIN music_playlist_entries pe ON pe.playlist_id = p.playlist_id
LEFT JOIN assets a ON a.asset_id = pe.track_id AND a.owner_id = p.owner_id AND a.lifecycle_state = 'active'
WHERE p.playlist_id = sqlc.arg(playlist_id) AND p.owner_id = sqlc.arg(owner_id)
GROUP BY p.playlist_id;
