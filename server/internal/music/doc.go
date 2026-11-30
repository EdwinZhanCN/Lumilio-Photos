// Package music is the Music capability: a first-class owner-scoped
// projection over Assets. It reuses Asset identity and media delivery but
// owns track, release, and artist meaning, field-level corrections,
// playlists, and bounded playback snapshots, without changing mixed-media
// Albums.
//
// [Service] (built by [New]) is the read and write API behind the music
// routes: tracks ([Track]), releases ([Album]), artists ([Artist]),
// playlists ([Playlist], [PlaylistEntry]), lyrics ([Lyrics]), and playback
// sessions ([PlaybackSession]) that snapshot a [PlaybackSource] up to a
// bounded size. Writes carry an expected revision and fail with
// [ErrConflict] when the row moved; [ErrNotFound], [ErrInvalid],
// [ErrUnavailable], [ErrPlaybackExpired], and [ErrPlaybackTooLarge] are the
// other outcomes callers map.
//
// Extracted audio metadata becomes a track inside the caller's catalog
// transaction through [SyncTrackFromAssetTx], so extracted facts, effective
// values, and searchable credits become visible together; user overrides
// ([TrackPatch]) always win over re-extraction. [Service.BackfillAll]
// reconciles audio Assets at startup, and [Service.ApplyAgentPlaylistTx]
// applies a confirmed Agent playlist effect inside its effect transaction.
package music
