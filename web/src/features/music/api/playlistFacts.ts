import type { MusicPlaylist } from "../model/music";

/**
 * The facts a Playlist row shows. The Server's Playlist projection carries
 * the entry count but neither a total duration nor a time of last change, so
 * those two are unavailable today and the table draws a dash for them.
 */
export interface PlaylistFacts {
  trackCount: number;
  /** Seconds, or `null` while the API does not expose it. */
  totalSeconds: number | null;
  /** When the playlist last changed, or `null` while the API does not expose it. */
  updatedAt: string | null;
}

export function playlistFacts(playlist: MusicPlaylist): PlaylistFacts {
  return { trackCount: playlist.entry_count ?? 0, totalSeconds: null, updatedAt: null };
}
