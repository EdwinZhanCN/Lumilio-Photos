-- name: SelectTrack :one
-- One track of the owner joined with its AUDIO Asset in any lifecycle state
-- (GetMusicTrack).
SELECT mt.track_id, mt.owner_id, mt.designation, mt.album_id, mt.title, mt.album_title, mt.artist_name,
	mt.album_artist_name, mt.genre, mt.release_date, mt.release_precision, mt.edition, mt.release_identifier,
	mt.disc_number, mt.disc_total, mt.track_number, mt.track_total, mt.is_compilation, mt.extracted_source_revision,
	mt.revision, a.original_filename, a.mime_type, a.duration, a.taken_time, a.lifecycle_state, a.liked, a.rating
	FROM music_tracks mt
	JOIN assets a ON a.asset_id = mt.track_id
	WHERE mt.track_id = ?1 AND mt.owner_id = ?2 AND a.type = 'AUDIO';

-- name: TrackCreditRows :many
SELECT ar.artist_id, ar.display_name, ta.position, ta.role
	FROM music_track_artists ta
	JOIN music_artists ar ON ar.artist_id = ta.artist_id
	JOIN music_tracks mt ON mt.track_id = ta.track_id
	WHERE ta.track_id = ?1 AND mt.owner_id = ?2
	ORDER BY ta.position, ar.artist_id;

-- name: AlbumCreditRows :many
SELECT ar.artist_id, ar.display_name, aa.position, aa.role
	FROM music_album_artists aa
	JOIN music_artists ar ON ar.artist_id = aa.artist_id
	JOIN music_albums ma ON ma.album_id = aa.album_id
	WHERE aa.album_id = ?1 AND ma.owner_id = ?2
	ORDER BY aa.position, ar.artist_id;

-- name: OverrideRows :many
SELECT field, value, is_present FROM music_track_overrides WHERE track_id = ?1 ORDER BY field;

-- name: TrackPage :many
-- A page of the owner's active audio tracks, filtered (ListMusicTracks), in
-- the default order.
-- The old statement chose the order with a bound sort, CASE WHEN ?5 = 'title'
-- THEN lower(mt.title) END ASC and one CASE per key; sqlc v1.30.0 does not
-- report a parameter of an ORDER BY, so each order is a statement of its own
-- and the store picks one by the sort. Every CASE but the chosen one is NULL
-- on every row, so each statement orders as the old one did with that sort.
-- param query: string
-- param liked_only: int64
-- param artist: string
SELECT mt.track_id, mt.owner_id, mt.designation, mt.album_id, mt.title, mt.album_title, mt.artist_name,
	mt.album_artist_name, mt.genre, mt.release_date, mt.release_precision, mt.edition, mt.release_identifier,
	mt.disc_number, mt.disc_total, mt.track_number, mt.track_total, mt.is_compilation, mt.extracted_source_revision,
	mt.revision, a.original_filename, a.mime_type, a.duration, a.taken_time, a.lifecycle_state, a.liked, a.rating
	FROM music_tracks mt
	JOIN assets a ON a.asset_id = mt.track_id
	WHERE mt.owner_id = sqlc.arg(owner_id) AND a.type = 'AUDIO' AND a.lifecycle_state = 'active'
	AND (sqlc.arg(query) = '' OR mt.title LIKE '%' || sqlc.arg(query) || '%' OR mt.artist_name LIKE '%' || sqlc.arg(query) || '%'
		OR mt.album_artist_name LIKE '%' || sqlc.arg(query) || '%' OR mt.album_title LIKE '%' || sqlc.arg(query) || '%'
		OR a.original_filename LIKE '%' || sqlc.arg(query) || '%')
	AND (sqlc.arg(liked_only) = 0 OR a.liked = 1)
	AND (sqlc.arg(artist) = '' OR EXISTS (SELECT 1 FROM music_track_artists ta WHERE ta.track_id = mt.track_id AND ta.artist_id = sqlc.arg(artist)))
	ORDER BY
		COALESCE(a.taken_time, a.upload_time) DESC,
		mt.track_id ASC
	LIMIT sqlc.arg(limit) OFFSET sqlc.arg(offset);

-- name: TrackPageByTitle :many
-- TrackPage in the order of sort 'title'.
-- param query: string
-- param liked_only: int64
-- param artist: string
SELECT mt.track_id, mt.owner_id, mt.designation, mt.album_id, mt.title, mt.album_title, mt.artist_name,
	mt.album_artist_name, mt.genre, mt.release_date, mt.release_precision, mt.edition, mt.release_identifier,
	mt.disc_number, mt.disc_total, mt.track_number, mt.track_total, mt.is_compilation, mt.extracted_source_revision,
	mt.revision, a.original_filename, a.mime_type, a.duration, a.taken_time, a.lifecycle_state, a.liked, a.rating
	FROM music_tracks mt
	JOIN assets a ON a.asset_id = mt.track_id
	WHERE mt.owner_id = sqlc.arg(owner_id) AND a.type = 'AUDIO' AND a.lifecycle_state = 'active'
	AND (sqlc.arg(query) = '' OR mt.title LIKE '%' || sqlc.arg(query) || '%' OR mt.artist_name LIKE '%' || sqlc.arg(query) || '%'
		OR mt.album_artist_name LIKE '%' || sqlc.arg(query) || '%' OR mt.album_title LIKE '%' || sqlc.arg(query) || '%'
		OR a.original_filename LIKE '%' || sqlc.arg(query) || '%')
	AND (sqlc.arg(liked_only) = 0 OR a.liked = 1)
	AND (sqlc.arg(artist) = '' OR EXISTS (SELECT 1 FROM music_track_artists ta WHERE ta.track_id = mt.track_id AND ta.artist_id = sqlc.arg(artist)))
	ORDER BY
		lower(mt.title) ASC,
		COALESCE(a.taken_time, a.upload_time) DESC,
		mt.track_id ASC
	LIMIT sqlc.arg(limit) OFFSET sqlc.arg(offset);

-- name: TrackPageByArtist :many
-- TrackPage in the order of sort 'artist'.
-- param query: string
-- param liked_only: int64
-- param artist: string
SELECT mt.track_id, mt.owner_id, mt.designation, mt.album_id, mt.title, mt.album_title, mt.artist_name,
	mt.album_artist_name, mt.genre, mt.release_date, mt.release_precision, mt.edition, mt.release_identifier,
	mt.disc_number, mt.disc_total, mt.track_number, mt.track_total, mt.is_compilation, mt.extracted_source_revision,
	mt.revision, a.original_filename, a.mime_type, a.duration, a.taken_time, a.lifecycle_state, a.liked, a.rating
	FROM music_tracks mt
	JOIN assets a ON a.asset_id = mt.track_id
	WHERE mt.owner_id = sqlc.arg(owner_id) AND a.type = 'AUDIO' AND a.lifecycle_state = 'active'
	AND (sqlc.arg(query) = '' OR mt.title LIKE '%' || sqlc.arg(query) || '%' OR mt.artist_name LIKE '%' || sqlc.arg(query) || '%'
		OR mt.album_artist_name LIKE '%' || sqlc.arg(query) || '%' OR mt.album_title LIKE '%' || sqlc.arg(query) || '%'
		OR a.original_filename LIKE '%' || sqlc.arg(query) || '%')
	AND (sqlc.arg(liked_only) = 0 OR a.liked = 1)
	AND (sqlc.arg(artist) = '' OR EXISTS (SELECT 1 FROM music_track_artists ta WHERE ta.track_id = mt.track_id AND ta.artist_id = sqlc.arg(artist)))
	ORDER BY
		lower(mt.artist_name) ASC,
		COALESCE(a.taken_time, a.upload_time) DESC,
		mt.track_id ASC
	LIMIT sqlc.arg(limit) OFFSET sqlc.arg(offset);

-- name: TrackPageByAlbum :many
-- TrackPage in the order of sort 'album'.
-- param query: string
-- param liked_only: int64
-- param artist: string
SELECT mt.track_id, mt.owner_id, mt.designation, mt.album_id, mt.title, mt.album_title, mt.artist_name,
	mt.album_artist_name, mt.genre, mt.release_date, mt.release_precision, mt.edition, mt.release_identifier,
	mt.disc_number, mt.disc_total, mt.track_number, mt.track_total, mt.is_compilation, mt.extracted_source_revision,
	mt.revision, a.original_filename, a.mime_type, a.duration, a.taken_time, a.lifecycle_state, a.liked, a.rating
	FROM music_tracks mt
	JOIN assets a ON a.asset_id = mt.track_id
	WHERE mt.owner_id = sqlc.arg(owner_id) AND a.type = 'AUDIO' AND a.lifecycle_state = 'active'
	AND (sqlc.arg(query) = '' OR mt.title LIKE '%' || sqlc.arg(query) || '%' OR mt.artist_name LIKE '%' || sqlc.arg(query) || '%'
		OR mt.album_artist_name LIKE '%' || sqlc.arg(query) || '%' OR mt.album_title LIKE '%' || sqlc.arg(query) || '%'
		OR a.original_filename LIKE '%' || sqlc.arg(query) || '%')
	AND (sqlc.arg(liked_only) = 0 OR a.liked = 1)
	AND (sqlc.arg(artist) = '' OR EXISTS (SELECT 1 FROM music_track_artists ta WHERE ta.track_id = mt.track_id AND ta.artist_id = sqlc.arg(artist)))
	ORDER BY
		lower(mt.album_title) ASC,
		COALESCE(a.taken_time, a.upload_time) DESC,
		mt.track_id ASC
	LIMIT sqlc.arg(limit) OFFSET sqlc.arg(offset);

-- name: TrackPageByTrack :many
-- TrackPage in the order of sort 'track'.
-- param query: string
-- param liked_only: int64
-- param artist: string
SELECT mt.track_id, mt.owner_id, mt.designation, mt.album_id, mt.title, mt.album_title, mt.artist_name,
	mt.album_artist_name, mt.genre, mt.release_date, mt.release_precision, mt.edition, mt.release_identifier,
	mt.disc_number, mt.disc_total, mt.track_number, mt.track_total, mt.is_compilation, mt.extracted_source_revision,
	mt.revision, a.original_filename, a.mime_type, a.duration, a.taken_time, a.lifecycle_state, a.liked, a.rating
	FROM music_tracks mt
	JOIN assets a ON a.asset_id = mt.track_id
	WHERE mt.owner_id = sqlc.arg(owner_id) AND a.type = 'AUDIO' AND a.lifecycle_state = 'active'
	AND (sqlc.arg(query) = '' OR mt.title LIKE '%' || sqlc.arg(query) || '%' OR mt.artist_name LIKE '%' || sqlc.arg(query) || '%'
		OR mt.album_artist_name LIKE '%' || sqlc.arg(query) || '%' OR mt.album_title LIKE '%' || sqlc.arg(query) || '%'
		OR a.original_filename LIKE '%' || sqlc.arg(query) || '%')
	AND (sqlc.arg(liked_only) = 0 OR a.liked = 1)
	AND (sqlc.arg(artist) = '' OR EXISTS (SELECT 1 FROM music_track_artists ta WHERE ta.track_id = mt.track_id AND ta.artist_id = sqlc.arg(artist)))
	ORDER BY
		mt.disc_number ASC,
		mt.track_number ASC,
		COALESCE(a.taken_time, a.upload_time) DESC,
		mt.track_id ASC
	LIMIT sqlc.arg(limit) OFFSET sqlc.arg(offset);

-- name: CountTracks :one
-- The number of tracks the filter of TrackPage matches; a playback source of
-- a query counts them before it reads any.
-- param query: string
-- param liked_only: int64
-- param artist: string
SELECT COUNT(*) AS total FROM music_tracks mt JOIN assets a ON a.asset_id = mt.track_id
	WHERE mt.owner_id = sqlc.arg(owner_id) AND a.type = 'AUDIO' AND a.lifecycle_state = 'active'
	AND (sqlc.arg(query) = '' OR mt.title LIKE '%' || sqlc.arg(query) || '%' OR mt.artist_name LIKE '%' || sqlc.arg(query) || '%'
		OR mt.album_artist_name LIKE '%' || sqlc.arg(query) || '%' OR mt.album_title LIKE '%' || sqlc.arg(query) || '%'
		OR a.original_filename LIKE '%' || sqlc.arg(query) || '%')
	AND (sqlc.arg(liked_only) = 0 OR a.liked = 1)
	AND (sqlc.arg(artist) = '' OR EXISTS (SELECT 1 FROM music_track_artists ta WHERE ta.track_id = mt.track_id AND ta.artist_id = sqlc.arg(artist)));

-- name: QueryTracks :many
-- The tracks a query or liked playback source snapshots, in the default order
-- of the track list, without a page (TrackPage's split by sort).
-- param query: string
-- param liked_only: int64
-- param artist: string
SELECT mt.track_id, mt.title FROM music_tracks mt
	JOIN assets a ON a.asset_id = mt.track_id
	WHERE mt.owner_id = sqlc.arg(owner_id) AND a.type = 'AUDIO' AND a.lifecycle_state = 'active'
	AND (sqlc.arg(query) = '' OR mt.title LIKE '%' || sqlc.arg(query) || '%' OR mt.artist_name LIKE '%' || sqlc.arg(query) || '%'
		OR mt.album_artist_name LIKE '%' || sqlc.arg(query) || '%' OR mt.album_title LIKE '%' || sqlc.arg(query) || '%'
		OR a.original_filename LIKE '%' || sqlc.arg(query) || '%')
	AND (sqlc.arg(liked_only) = 0 OR a.liked = 1)
	AND (sqlc.arg(artist) = '' OR EXISTS (SELECT 1 FROM music_track_artists ta WHERE ta.track_id = mt.track_id AND ta.artist_id = sqlc.arg(artist)))
	ORDER BY
		COALESCE(a.taken_time, a.upload_time) DESC,
		mt.track_id ASC;

-- name: QueryTracksByTitle :many
-- QueryTracks in the order of sort 'title'.
-- param query: string
-- param liked_only: int64
-- param artist: string
SELECT mt.track_id, mt.title FROM music_tracks mt
	JOIN assets a ON a.asset_id = mt.track_id
	WHERE mt.owner_id = sqlc.arg(owner_id) AND a.type = 'AUDIO' AND a.lifecycle_state = 'active'
	AND (sqlc.arg(query) = '' OR mt.title LIKE '%' || sqlc.arg(query) || '%' OR mt.artist_name LIKE '%' || sqlc.arg(query) || '%'
		OR mt.album_artist_name LIKE '%' || sqlc.arg(query) || '%' OR mt.album_title LIKE '%' || sqlc.arg(query) || '%'
		OR a.original_filename LIKE '%' || sqlc.arg(query) || '%')
	AND (sqlc.arg(liked_only) = 0 OR a.liked = 1)
	AND (sqlc.arg(artist) = '' OR EXISTS (SELECT 1 FROM music_track_artists ta WHERE ta.track_id = mt.track_id AND ta.artist_id = sqlc.arg(artist)))
	ORDER BY
		lower(mt.title) ASC,
		COALESCE(a.taken_time, a.upload_time) DESC,
		mt.track_id ASC;

-- name: QueryTracksByArtist :many
-- QueryTracks in the order of sort 'artist'.
-- param query: string
-- param liked_only: int64
-- param artist: string
SELECT mt.track_id, mt.title FROM music_tracks mt
	JOIN assets a ON a.asset_id = mt.track_id
	WHERE mt.owner_id = sqlc.arg(owner_id) AND a.type = 'AUDIO' AND a.lifecycle_state = 'active'
	AND (sqlc.arg(query) = '' OR mt.title LIKE '%' || sqlc.arg(query) || '%' OR mt.artist_name LIKE '%' || sqlc.arg(query) || '%'
		OR mt.album_artist_name LIKE '%' || sqlc.arg(query) || '%' OR mt.album_title LIKE '%' || sqlc.arg(query) || '%'
		OR a.original_filename LIKE '%' || sqlc.arg(query) || '%')
	AND (sqlc.arg(liked_only) = 0 OR a.liked = 1)
	AND (sqlc.arg(artist) = '' OR EXISTS (SELECT 1 FROM music_track_artists ta WHERE ta.track_id = mt.track_id AND ta.artist_id = sqlc.arg(artist)))
	ORDER BY
		lower(mt.artist_name) ASC,
		COALESCE(a.taken_time, a.upload_time) DESC,
		mt.track_id ASC;

-- name: QueryTracksByAlbum :many
-- QueryTracks in the order of sort 'album'.
-- param query: string
-- param liked_only: int64
-- param artist: string
SELECT mt.track_id, mt.title FROM music_tracks mt
	JOIN assets a ON a.asset_id = mt.track_id
	WHERE mt.owner_id = sqlc.arg(owner_id) AND a.type = 'AUDIO' AND a.lifecycle_state = 'active'
	AND (sqlc.arg(query) = '' OR mt.title LIKE '%' || sqlc.arg(query) || '%' OR mt.artist_name LIKE '%' || sqlc.arg(query) || '%'
		OR mt.album_artist_name LIKE '%' || sqlc.arg(query) || '%' OR mt.album_title LIKE '%' || sqlc.arg(query) || '%'
		OR a.original_filename LIKE '%' || sqlc.arg(query) || '%')
	AND (sqlc.arg(liked_only) = 0 OR a.liked = 1)
	AND (sqlc.arg(artist) = '' OR EXISTS (SELECT 1 FROM music_track_artists ta WHERE ta.track_id = mt.track_id AND ta.artist_id = sqlc.arg(artist)))
	ORDER BY
		lower(mt.album_title) ASC,
		COALESCE(a.taken_time, a.upload_time) DESC,
		mt.track_id ASC;

-- name: QueryTracksByTrack :many
-- QueryTracks in the order of sort 'track'.
-- param query: string
-- param liked_only: int64
-- param artist: string
SELECT mt.track_id, mt.title FROM music_tracks mt
	JOIN assets a ON a.asset_id = mt.track_id
	WHERE mt.owner_id = sqlc.arg(owner_id) AND a.type = 'AUDIO' AND a.lifecycle_state = 'active'
	AND (sqlc.arg(query) = '' OR mt.title LIKE '%' || sqlc.arg(query) || '%' OR mt.artist_name LIKE '%' || sqlc.arg(query) || '%'
		OR mt.album_artist_name LIKE '%' || sqlc.arg(query) || '%' OR mt.album_title LIKE '%' || sqlc.arg(query) || '%'
		OR a.original_filename LIKE '%' || sqlc.arg(query) || '%')
	AND (sqlc.arg(liked_only) = 0 OR a.liked = 1)
	AND (sqlc.arg(artist) = '' OR EXISTS (SELECT 1 FROM music_track_artists ta WHERE ta.track_id = mt.track_id AND ta.artist_id = sqlc.arg(artist)))
	ORDER BY
		mt.disc_number ASC,
		mt.track_number ASC,
		COALESCE(a.taken_time, a.upload_time) DESC,
		mt.track_id ASC;

-- name: AssetFacts :one
SELECT owner_id, type, original_filename, updated_at, specific_metadata FROM assets WHERE asset_id = ?1;

-- name: TrackDesignationAlbum :one
SELECT designation, album_id FROM music_tracks WHERE track_id = ?1 AND owner_id = ?2;

-- name: AlbumByRelease :one
SELECT album_id, artist_source FROM music_albums
	WHERE owner_id = ?1 AND title = ?2 AND release_identifier = ?3 LIMIT 1;

-- name: SyncTrackRow :exec
-- The effective values of a sync (UpsertMusicTrack's update, service.go:766-849).
UPDATE music_tracks SET owner_id = ?2, designation = ?3, album_id = ?4, title = ?5, album_title = ?6,
		artist_name = ?7, album_artist_name = ?8, genre = ?9, release_date = ?10, release_precision = ?11, edition = ?12,
		release_identifier = ?13, disc_number = ?14, disc_total = ?15, track_number = ?16, track_total = ?17,
		is_compilation = ?18, extracted_artists = ?19, extracted_album_artists = ?20, extracted_artist_ids = ?21,
		extracted_album_artist_ids = ?22, extracted_source_revision = ?23, revision = revision + 1, updated_at = ?24
	WHERE track_id = ?1;

-- name: AlbumArtistSource :one
SELECT artist_source FROM music_albums WHERE album_id = ?1 AND owner_id = ?2;

-- name: ArtistsByName :many
SELECT artist_id, external_id FROM music_artists WHERE owner_id = ?1 AND normalized_name = ?2 ORDER BY artist_id;

-- name: CreateArtist :exec
INSERT INTO music_artists (artist_id, owner_id, display_name, normalized_name, external_id, revision, created_at, updated_at)
	VALUES (?1, ?2, ?3, ?4, ?5, 1, ?6, ?6);

-- name: ClearTrackArtists :exec
-- The outer track_id is qualified: sqlc v1.30.0 reads it as ambiguous with
-- the subquery's.
DELETE FROM music_track_artists WHERE music_track_artists.track_id = ?1
	AND EXISTS (SELECT 1 FROM music_tracks mt WHERE mt.track_id = ?1 AND mt.owner_id = ?2);

-- name: AddTrackArtist :exec
-- param position: int64
INSERT INTO music_track_artists (track_id, artist_id, position, role)
	SELECT sqlc.arg(track_id), sqlc.arg(artist_id), sqlc.arg(position), 'track_artist'
	WHERE EXISTS (SELECT 1 FROM music_tracks mt WHERE mt.track_id = sqlc.arg(track_id) AND mt.owner_id = sqlc.arg(owner_id))
	AND EXISTS (SELECT 1 FROM music_artists WHERE artist_id = sqlc.arg(artist_id) AND owner_id = sqlc.arg(owner_id));

-- name: PutOverride :exec
-- param updated_at: db.Time
INSERT INTO music_track_overrides (track_id, field, value, is_present, updated_at)
	VALUES (?1, ?2, ?3, ?4, ?5)
	ON CONFLICT (track_id, field) DO UPDATE SET value = excluded.value, is_present = excluded.is_present, updated_at = excluded.updated_at;

-- name: UpdateTrackRow :execrows
-- Fenced on the revision the writer read (UpdateMusicTrack, music.sql:138-160).
UPDATE music_tracks SET designation = ?4, album_id = ?5, title = ?6, album_title = ?7, artist_name = ?8,
		album_artist_name = ?9, genre = ?10, release_date = ?11, release_precision = ?12, edition = ?13,
		disc_number = ?14, disc_total = ?15, track_number = ?16, track_total = ?17, is_compilation = ?18,
		revision = revision + 1, updated_at = ?19
	WHERE track_id = ?1 AND owner_id = ?2 AND revision = ?3;

-- name: MarkAlbumCreditsManual :exec
UPDATE music_albums SET artist_source = 'manual', revision = revision + 1, updated_at = ?3
	WHERE album_id = ?1 AND owner_id = ?2;

-- name: DeleteOverrides :exec
DELETE FROM music_track_overrides WHERE track_id = ?1;

-- name: LyricsOf :one
-- column content: string
-- column revision: int64
SELECT COALESCE(l.content, '') AS content, COALESCE(l.revision, 0) AS revision
	FROM music_tracks mt
	LEFT JOIN music_track_lyrics l ON l.track_id = mt.track_id
	JOIN assets a ON a.asset_id = mt.track_id AND a.lifecycle_state = 'active'
	WHERE mt.track_id = ?1 AND mt.owner_id = ?2;

-- name: WriteLyrics :exec
INSERT INTO music_track_lyrics (track_id, content, revision) VALUES (?1, ?2, 1)
	ON CONFLICT (track_id) DO UPDATE SET content = excluded.content, revision = music_track_lyrics.revision + 1;

-- name: CreateAlbum :exec
INSERT INTO music_albums (album_id, owner_id, title, release_date, release_precision, edition,
		release_identifier, source_group, artist_source, cover_asset_id, revision, created_at, updated_at)
	VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, '', ?8, ?9, 1, ?10, ?10);

-- name: ClearAlbumArtists :exec
-- The outer album_id is qualified: sqlc v1.30.0 reads it as ambiguous with
-- the subquery's.
DELETE FROM music_album_artists WHERE music_album_artists.album_id = ?1
	AND EXISTS (SELECT 1 FROM music_albums ma WHERE ma.album_id = ?1 AND ma.owner_id = ?2);

-- name: AddAlbumArtist :exec
-- param position: int64
INSERT INTO music_album_artists (album_id, artist_id, position, role)
	SELECT sqlc.arg(album_id), sqlc.arg(artist_id), sqlc.arg(position), 'album_artist'
	WHERE EXISTS (SELECT 1 FROM music_albums ma WHERE ma.album_id = sqlc.arg(album_id) AND ma.owner_id = sqlc.arg(owner_id))
	AND EXISTS (SELECT 1 FROM music_artists WHERE artist_id = sqlc.arg(artist_id) AND owner_id = sqlc.arg(owner_id));

-- name: SelectAlbum :one
-- One album of the owner with the number of its active tracks.
SELECT ma.album_id, ma.owner_id, ma.title, ma.release_date, ma.release_precision, ma.edition, ma.release_identifier,
	ma.artist_source, ma.cover_asset_id, ma.favorite, ma.revision, COUNT(DISTINCT a.asset_id) AS track_count
	FROM music_albums ma
	LEFT JOIN music_tracks mt ON mt.album_id = ma.album_id
	LEFT JOIN assets a ON a.asset_id = mt.track_id AND a.lifecycle_state = 'active'
	WHERE ma.album_id = ?1 AND ma.owner_id = ?2 GROUP BY ma.album_id;

-- name: AlbumTrackRows :many
-- The active audio tracks of an album in disc and track order
-- (ListMusicAlbumTracks).
SELECT mt.track_id, mt.owner_id, mt.designation, mt.album_id, mt.title, mt.album_title, mt.artist_name,
	mt.album_artist_name, mt.genre, mt.release_date, mt.release_precision, mt.edition, mt.release_identifier,
	mt.disc_number, mt.disc_total, mt.track_number, mt.track_total, mt.is_compilation, mt.extracted_source_revision,
	mt.revision, a.original_filename, a.mime_type, a.duration, a.taken_time, a.lifecycle_state, a.liked, a.rating
	FROM music_tracks mt
	JOIN assets a ON a.asset_id = mt.track_id
	WHERE mt.album_id = ?1 AND mt.owner_id = ?2 AND a.type = 'AUDIO' AND a.lifecycle_state = 'active'
	ORDER BY mt.disc_number IS NULL, mt.disc_number, mt.track_number IS NULL, mt.track_number, mt.track_id;

-- name: AlbumPage :many
-- param favorites_only: int64
-- param query: string
SELECT ma.album_id, ma.owner_id, ma.title, ma.release_date, ma.release_precision, ma.edition, ma.release_identifier,
	ma.artist_source, ma.cover_asset_id, ma.favorite, ma.revision, COUNT(DISTINCT a.asset_id) AS track_count
	FROM music_albums ma
	LEFT JOIN music_tracks mt ON mt.album_id = ma.album_id
	LEFT JOIN assets a ON a.asset_id = mt.track_id AND a.lifecycle_state = 'active'
	WHERE ma.owner_id = sqlc.arg(owner_id) AND (sqlc.arg(favorites_only) = 0 OR ma.favorite = 1)
	AND (sqlc.arg(query) = '' OR ma.title LIKE '%' || sqlc.arg(query) || '%')
	GROUP BY ma.album_id ORDER BY lower(ma.title), ma.album_id LIMIT sqlc.arg(limit) OFFSET sqlc.arg(offset);

-- name: CountAlbums :one
-- param favorites_only: int64
-- param query: string
SELECT COUNT(*) AS total FROM music_albums WHERE owner_id = sqlc.arg(owner_id) AND (sqlc.arg(favorites_only) = 0 OR favorite = 1)
	AND (sqlc.arg(query) = '' OR title LIKE '%' || sqlc.arg(query) || '%');

-- name: CoverAsset :one
SELECT owner_id, lifecycle_state FROM assets WHERE asset_id = ?1;

-- name: UpdateAlbumRow :execrows
UPDATE music_albums SET favorite = ?4, title = ?5, release_date = ?6, release_precision = ?7, edition = ?8,
		artist_source = ?9, cover_asset_id = ?10, revision = revision + 1, updated_at = ?11
	WHERE album_id = ?1 AND owner_id = ?2 AND revision = ?3;

-- name: SelectArtist :one
SELECT ar.artist_id, ar.owner_id, ar.display_name, ar.favorite, ar.revision,
	COUNT(DISTINCT ta_asset.asset_id) AS track_count, COUNT(DISTINCT aa.album_id) AS album_count
	FROM music_artists ar
	LEFT JOIN music_track_artists ta ON ta.artist_id = ar.artist_id
	LEFT JOIN assets ta_asset ON ta_asset.asset_id = ta.track_id AND ta_asset.lifecycle_state = 'active'
	LEFT JOIN music_album_artists aa ON aa.artist_id = ar.artist_id
	WHERE ar.artist_id = ?1 AND ar.owner_id = ?2 GROUP BY ar.artist_id;

-- name: ArtistPage :many
-- param favorites_only: int64
-- param query: string
SELECT ar.artist_id, ar.owner_id, ar.display_name, ar.favorite, ar.revision,
	COUNT(DISTINCT ta_asset.asset_id) AS track_count, COUNT(DISTINCT aa.album_id) AS album_count
	FROM music_artists ar
	LEFT JOIN music_track_artists ta ON ta.artist_id = ar.artist_id
	LEFT JOIN assets ta_asset ON ta_asset.asset_id = ta.track_id AND ta_asset.lifecycle_state = 'active'
	LEFT JOIN music_album_artists aa ON aa.artist_id = ar.artist_id
	WHERE ar.owner_id = sqlc.arg(owner_id) AND (sqlc.arg(favorites_only) = 0 OR ar.favorite = 1)
	AND (sqlc.arg(query) = '' OR ar.display_name LIKE '%' || sqlc.arg(query) || '%')
	GROUP BY ar.artist_id ORDER BY lower(ar.display_name), ar.artist_id LIMIT sqlc.arg(limit) OFFSET sqlc.arg(offset);

-- name: CountArtists :one
-- param favorites_only: int64
-- param query: string
SELECT COUNT(*) AS total FROM music_artists WHERE owner_id = sqlc.arg(owner_id) AND (sqlc.arg(favorites_only) = 0 OR favorite = 1)
	AND (sqlc.arg(query) = '' OR display_name LIKE '%' || sqlc.arg(query) || '%');

-- name: UpdateArtistRow :execrows
UPDATE music_artists SET favorite = ?4, display_name = ?5, normalized_name = ?6, revision = revision + 1, updated_at = ?7
	WHERE artist_id = ?1 AND owner_id = ?2 AND revision = ?3;

-- name: SelectPlaylist :one
-- The duration adds up the tracks that are there to play; NULL while one of
-- them has none recorded.
-- column duration: *float64
SELECT p.playlist_id, p.owner_id, p.title, p.description, p.revision, COUNT(pe.entry_id) AS entry_count,
		p.updated_at, CAST(CASE WHEN SUM(a.asset_id IS NOT NULL AND a.duration IS NULL) > 0 THEN NULL ELSE COALESCE(SUM(a.duration), 0) END AS REAL) AS duration
	FROM music_playlists p LEFT JOIN music_playlist_entries pe ON pe.playlist_id = p.playlist_id
	LEFT JOIN assets a ON a.asset_id = pe.track_id AND a.owner_id = p.owner_id AND a.lifecycle_state = 'active'
	WHERE p.playlist_id = ?1 AND p.owner_id = ?2 GROUP BY p.playlist_id;

-- name: PlaylistPage :many
-- Each row as SelectPlaylist reads it.
-- column duration: *float64
SELECT p.playlist_id, p.owner_id, p.title, p.description, p.revision, COUNT(pe.entry_id) AS entry_count,
		p.updated_at, CAST(CASE WHEN SUM(a.asset_id IS NOT NULL AND a.duration IS NULL) > 0 THEN NULL ELSE COALESCE(SUM(a.duration), 0) END AS REAL) AS duration
	FROM music_playlists p LEFT JOIN music_playlist_entries pe ON pe.playlist_id = p.playlist_id
	LEFT JOIN assets a ON a.asset_id = pe.track_id AND a.owner_id = p.owner_id AND a.lifecycle_state = 'active'
	WHERE p.owner_id = ?1 GROUP BY p.playlist_id ORDER BY p.updated_at DESC, p.playlist_id LIMIT ?2 OFFSET ?3;

-- name: CountPlaylists :one
SELECT COUNT(*) AS total FROM music_playlists WHERE owner_id = ?1;

-- name: LookupPlaylists :many
-- param query: string
SELECT playlist_id, title, revision FROM music_playlists
	WHERE owner_id = sqlc.arg(owner_id) AND title LIKE '%' || sqlc.arg(query) || '%' ORDER BY lower(title), playlist_id LIMIT 20;

-- name: CreatePlaylist :exec
INSERT INTO music_playlists (playlist_id, owner_id, title, description, revision, created_at, updated_at)
	VALUES (?1, ?2, ?3, ?4, 1, ?5, ?5);

-- name: UpdatePlaylistRow :execrows
UPDATE music_playlists SET title = ?4, description = ?5, revision = revision + 1, updated_at = ?6
	WHERE playlist_id = ?1 AND owner_id = ?2 AND revision = ?3;

-- name: DeletePlaylist :exec
DELETE FROM music_playlists WHERE playlist_id = ?1 AND owner_id = ?2;

-- name: EntryRows :many
-- The entries of a playlist in order, with the title and lifecycle of their
-- track where it is still the owner's.
-- column title: *string
-- column lifecycle_state: *string
SELECT pe.entry_id, pe.playlist_id, pe.track_id, pe.saved_title, pe.position, pe.idempotency_key,
		mt.title, a.lifecycle_state
	FROM music_playlist_entries pe
	JOIN music_playlists p ON p.playlist_id = pe.playlist_id
	LEFT JOIN music_tracks mt ON mt.track_id = pe.track_id AND mt.owner_id = p.owner_id
	LEFT JOIN assets a ON a.asset_id = mt.track_id
	WHERE pe.playlist_id = ?1 AND p.owner_id = ?2
	ORDER BY pe.position, pe.entry_id;

-- name: BumpPlaylist :execrows
-- Fenced on the revision the writer read.
UPDATE music_playlists SET revision = revision + 1, updated_at = ?4
	WHERE playlist_id = ?1 AND owner_id = ?2 AND revision = ?3;

-- name: EntryByKey :one
SELECT pe.entry_id FROM music_playlist_entries pe
	JOIN music_playlists p ON p.playlist_id = pe.playlist_id
	WHERE pe.playlist_id = ?1 AND pe.idempotency_key = ?2 AND p.owner_id = ?3;

-- name: NextPosition :one
-- column next_position: int64
SELECT COALESCE(MAX(position) + 1, 0) AS next_position FROM music_playlist_entries WHERE playlist_id = ?1;

-- name: CreatePlaylistEntry :exec
INSERT INTO music_playlist_entries (entry_id, playlist_id, track_id, saved_title, position, idempotency_key, created_at, updated_at)
	VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?7);

-- name: DeletePlaylistEntry :exec
DELETE FROM music_playlist_entries WHERE entry_id = ?1 AND playlist_id = ?2;

-- name: MoveEntry :exec
UPDATE music_playlist_entries SET position = ?3, updated_at = ?4 WHERE entry_id = ?1 AND playlist_id = ?2;

-- name: CountTrackEntries :one
SELECT COUNT(*) AS total FROM music_playlist_entries WHERE playlist_id = ?1 AND track_id = ?2;

-- name: CreateAgentEntry :exec
-- The entry's id is its idempotency key (ApplyAgentPlaylistTx).
INSERT INTO music_playlist_entries (entry_id, playlist_id, track_id, saved_title, position, idempotency_key, created_at, updated_at)
	VALUES (?1, ?2, ?3, ?4, ?5, ?1, ?6, ?6);

-- name: CreateSession :exec
-- The status is the state the (none) row's CreateAnother cell inserts (amendment 537).
INSERT INTO music_playback_sessions (session_id, owner_id, source_kind, source_id, source_revision, status, expires_at, created_at, updated_at)
	VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?8);

-- name: CreatePlaybackEntry :exec
INSERT INTO music_playback_entries (entry_id, session_id, sequence, track_id, source_entry_id, saved_title)
	VALUES (?1, ?2, ?3, ?4, ?5, ?6);

-- name: SelectSession :one
SELECT status, expires_at FROM music_playback_sessions WHERE session_id = ?1 AND owner_id = ?2;

-- name: PlaybackEntryPage :many
-- A page of a session's snapshot with each track as it is now, where it is
-- still the owner's.
-- column title: *string
-- column artist_name: *string
-- column album_title: *string
-- column mime_type: *string
-- column lifecycle_state: *string
SELECT pe.entry_id, pe.sequence, pe.track_id, pe.source_entry_id, pe.saved_title,
		mt.title, mt.artist_name, mt.album_title, a.mime_type, a.duration, a.lifecycle_state
	FROM music_playback_entries pe
	JOIN music_playback_sessions ps ON ps.session_id = pe.session_id
	LEFT JOIN music_tracks mt ON mt.track_id = pe.track_id AND mt.owner_id = ps.owner_id
	LEFT JOIN assets a ON a.asset_id = mt.track_id AND a.owner_id = ps.owner_id
	WHERE pe.session_id = ?1 AND ps.owner_id = ?2
	ORDER BY pe.sequence, pe.entry_id LIMIT ?3 OFFSET ?4;

-- name: CountPlaybackEntries :one
SELECT COUNT(*) AS total FROM music_playback_entries pe
	JOIN music_playback_sessions ps ON ps.session_id = pe.session_id
	WHERE pe.session_id = ?1 AND ps.owner_id = ?2;

-- name: ExpireSession :exec
-- Event ExpireRequest: no status predicate, so a repeat is idempotent. The
-- status is the state the row's ExpireRequest cell takes it to.
UPDATE music_playback_sessions SET status = ?3, updated_at = ?4 WHERE session_id = ?1 AND owner_id = ?2;
