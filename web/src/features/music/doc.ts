/**
 * # Music
 *
 * Music owns the first-class local listening domain: audio tracks, release
 * albums, artist credits, playlists, and transient playback sessions. Asset
 * storage, likes, trash, and media delivery remain owned by Assets; this
 * feature stores only the music projection and user corrections.
 *
 * ## State
 *
 * TanStack Query owns catalog facts through the hooks in
 * {@link useMusicTracks}, {@link useMusicAlbums}, {@link useMusicArtists},
 * {@link useMusicPlaylists}, and their detail counterparts. URL parameters
 * select the browse view and search state. {@link MusicPlayerProvider} owns
 * the one authenticated audio engine, its queue cursor, and transient
 * controls. An owner-scoped browser snapshot restores the queue and seek
 * position in a paused state after refresh; no media URLs are persisted. The
 * queue is a playback-session projection, not a second saved playlist.
 *
 * ## Flows
 *
 * {@link MusicLibraryFlow} is the Music page, a Table page: the header
 * "Music" with its count, then Playlists, Albums, Artists, and Tracks as
 * tabs. The active tab is the `view` URL parameter; the top-bar search
 * arrives as `q` and shows as one removable chip. Playlists is a table whose
 * first row is Liked tracks. Albums are cover tiles with Play on hover, Artists
 * are a table, and Tracks are {@link MusicTrackTable} rows with 32 px artwork,
 * title over artist, Music Album, liked, and time; the playing row takes
 * `accent-soft`. Each tab handles loading, empty, filtered-empty, and error
 * through the shared collection states. A Music Album page puts 200 px artwork
 * beside its typographic header and numbers its tracks by disc; Artist,
 * Playlist, and Track pages follow the same rules without a picture.
 * Playlist rows show the track count; their total time and last change are
 * not in the API yet and read as a dash. Create and add-to-playlist dialogs
 * close after success; a failed initial add reuses the newly created
 * playlist on retry. Each track row can start a server-backed snapshot, so
 * playing a search, album, or playlist is not limited to the rows currently
 * rendered.
 *
 * ```mermaid
 * flowchart LR
 *   Browse --> Detail
 *   Browse --> Player
 *   Detail --> Player
 * ```
 *
 * ## Agent integration
 *
 * {@link MusicAgentResult} hydrates owner/thread-scoped refs inside Lumilio chat.
 * Explicit audition uses the same player with a bounded ordered preview queue.
 * Selection edits attach the exact chosen order to the next Agent turn. Metadata
 * search does not infer acoustic mood. Playlist creation and append use the
 * existing confirmed effect journal: revision/ownership rechecks, entry writes
 * and the durable receipt share one transaction. Existing playlist occurrences
 * retain their identities, and retries return the original receipt.
 *
 * ## Data
 *
 * {@link MusicPlayerDock} is composed once by the application shell beside
 * the outlet. The 64 px bar draws progress as the accent line along its top
 * edge. It opens {@link MusicNowPlaying}, the expanded player, without
 * replacing the audio engine: large artwork on a background sampled from the
 * artwork, kept legible by a contrast guard (light text, a scrim layer when
 * the colour is too light, no tint when even that fails), with lyrics and the
 * queue table beside it. It is static: nothing loops or turns. Music routes
 * use the shared navigation chrome while the shared shell preserves playback. The engine collects playback-session pages before publishing an
 * editable queue, keeps duplicate
 * playlist occurrences distinct, and coordinates with the neutral media
 * playback event used by Assets. Original audio files are never rewritten by
 * metadata corrections. Album/artist favorites are owner-scoped catalog
 * preferences. Asset ratings (0–5) are exposed by the Music projection and
 * edited through the Asset rating endpoint. Playlist artwork is derived from
 * the first live owner-scoped entry with an available medium thumbnail.
 * Local plain-text and LRC lyrics use optimistic revisions and never
 * require an online provider. Embedded artwork is generated through the
 * existing fenced Asset derivative pipeline alongside the waveform. The expanded
 * player seeks with a neutral slider and synchronizes LRC timestamps;
 * clicking a timed line seeks the existing audio engine. The server's
 * waveform image is not drawn: it cannot be tinted to the palette.
 *
 * @module
 */
import type { MusicAgentResult } from "./components/MusicAgentResult.tsx";
import type MusicPlayerDock from "./components/MusicPlayerDock.tsx";
import type MusicNowPlaying from "./components/MusicNowPlaying.tsx";
import type MusicTrackTable from "./components/MusicTrackTable.tsx";
import type {
  useMusicAlbums,
  useMusicArtists,
  useMusicPlaylists,
  useMusicTracks,
} from "./api/useMusic.ts";
import type MusicLibraryFlow from "./flows/browse/MusicLibraryFlow.tsx";
import type { MusicPlayerProvider } from "./state/MusicPlayerProvider.tsx";

export {};
