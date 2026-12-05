// Package music is the HTTP transport of the music library: tracks and their
// field-level overrides and lyrics, first-class albums and artists, durable
// playlists, and playback sessions that snapshot a source for stable queue
// paging. Its operations are registered on Huma through
// [server/internal/api/httpx], behind a signed-in user on an initialized
// Server, and call [server/internal/music.Service].
//
// Every operation is scoped to the signed-in user's library; none takes an
// owner from the request. Conflicting revisions answer 409, an expired
// playback session 410, and a playback source over the snapshot bound 413.
package music
