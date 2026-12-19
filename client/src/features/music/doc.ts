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
 * pages; {@link keepPlayback} saves and restores it per user. A like confirmed
 * in this session ({@link toggleLike}) shows in every like control at once: a
 * table row, the dock, Now playing and the track page.
 *
 * The library opens on Playlists by default. The route selects the tab
 * and query. Track requests include the sort and page. Creating a playlist
 * from the library reuses the dialog for adding a track. Detail pages show
 * {@link MusicDetailStatus} until their item loads, and the result of a change
 * as one quiet line ({@link musicFeedback}), as web/'s useMusicFeedback.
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
import type { MusicDetailStatus, musicFeedback, toggleLike } from "./MusicParts";

export {};
