/**
 * # Music
 *
 * Music owns listening: tracks, albums, artists and playlists, the player and
 * its dock, the track's corrections and lyrics, and Now playing. Asset storage,
 * likes and ratings stay with Assets.
 *
 * ## State
 *
 * The player is module state ({@link queue}, {@link current}, {@link repeat},
 * {@link shuffle}, {@link volume}) with one nsh `AudioPlayer`, so sound outlives
 * pages; {@link keepPlayback} saves and restores it per user.
 *
 * ## Flows
 *
 * ```mermaid
 * flowchart LR
 *   MusicPage --> MusicAlbumPage
 *   MusicPage --> MusicArtistPage
 *   MusicPage --> MusicTrackPage
 *   MusicPlaylistPage --> playSource
 *   MusicTrackPage --> AddToPlaylistDialog
 *   PlayerDock --> NowPlaying
 * ```
 *
 * ## Data
 *
 * {@link playSource} turns a source into a Server playback session
 * ({@link createPlaybackSession}); {@link listTracks}, {@link getTrack},
 * {@link correctTrack} and {@link resetTrack} serve the library and its
 * corrections.
 *
 * @module
 */
import type { AddToPlaylistDialog } from "./AddToPlaylistDialog";
import type { MusicAlbumPage } from "./MusicAlbumPage";
import type { MusicArtistPage } from "./MusicArtistPage";
import type { MusicPage } from "./MusicPage";
import type { MusicPlaylistPage } from "./MusicPlaylistPage";
import type { MusicTrackPage } from "./MusicTrackPage";
import type { NowPlaying } from "./NowPlaying";
import type { PlayerDock } from "./PlayerDock";
import type { correctTrack, createPlaybackSession, getTrack, listTracks, resetTrack } from "./api";
import type { current, keepPlayback, playSource, queue, repeat, shuffle, volume } from "./player";

export {};
