package app

import "testing"

// Amendment 437: music's schema is registered at its batch (DESIGN 3.1) with
// its tables.
func TestMusicCoreSchemaRegisteredAtItsBatch(t *testing.T) {
	requireSchema(t, "music", 10, "music_tracks", "music_playback_sessions", "music_playlist_entries")
}
