// Copied from web/src/features/music/model/music.ts (contract 1).
import type { components } from "lumilio-api";

export type MusicTrack = components["schemas"]["MusicTrackDTO"];
export type MusicAlbum = components["schemas"]["MusicAlbumDTO"];
export type MusicArtist = components["schemas"]["MusicArtistDTO"];
export type MusicPlaylist = components["schemas"]["MusicPlaylistDTO"];
export type MusicPlaylistEntry = components["schemas"]["MusicPlaylistEntryDTO"];
export type MusicPlaybackEntry = components["schemas"]["MusicPlaybackEntryDTO"];
export type MusicPlaybackSource = components["schemas"]["MusicPlaybackSourceRequestDTO"];

export type MusicView = "overview" | "tracks" | "albums" | "artists" | "playlists";

export type MusicQueueItem = {
  track: MusicTrack;
  entryId?: string;
  available: boolean;
  savedTitle?: string;
};

export function trackId(track: MusicTrack): string {
  return track.track_id ?? "";
}

export function trackTitle(track: MusicTrack): string {
  return track.title?.trim() || track.original_filename?.trim() || "Untitled track";
}

export function trackArtist(track: MusicTrack): string {
  const credits = track.artists?.map((credit) => credit.display_name?.trim()).filter((name): name is string => Boolean(name));
  return credits?.join(", ") || track.artist_name?.trim() || "Unknown artist";
}

export function trackAlbum(track: MusicTrack): string {
  return track.album_title?.trim() || "Unknown album";
}

export function sortMusicTracks(tracks: MusicTrack[], sort: "" | "title" | "artist" | "album" | "track"): MusicTrack[] {
  // "" = keep the source order (recently added).
  if (sort === "") return tracks;
  if (sort === "track") {
    return [...tracks].sort((a, b) => {
      const discA = a.disc_number ?? 0;
      const discB = b.disc_number ?? 0;
      if (discA !== discB) return discA - discB;
      return (a.track_number ?? 0) - (b.track_number ?? 0);
    });
  }
  const key = (track: MusicTrack) => (sort === "title" ? trackTitle(track) : sort === "artist" ? trackArtist(track) : trackAlbum(track));
  return [...tracks].sort((a, b) => key(a).localeCompare(key(b)));
}

export function formatMusicDuration(seconds?: number): string {
  if (seconds == null || !Number.isFinite(seconds) || seconds < 0) return "—";
  const two = (value: number) => value.toString().padStart(2, "0");
  const hours = Math.floor(seconds / 3600);
  const minutes = Math.floor(seconds / 60) % 60;
  const remaining = two(Math.floor(seconds % 60));
  return hours > 0 ? `${hours}:${two(minutes)}:${remaining}` : `${minutes}:${remaining}`;
}

// musicTrack completes a track known only in part, such as one rebuilt from a
// playback page, leaving every field it is not given at its empty value.
export function musicTrack(fields: Partial<MusicTrack>): MusicTrack {
  return {
    track_id: "",
    owner_id: 0,
    title: "",
    artist_name: "",
    album_title: "",
    album_artist_name: "",
    designation: "music",
    genre: "",
    release_precision: "unknown",
    edition: "",
    release_identifier: "",
    compilation: false,
    extracted_source_revision: 0,
    revision: 0,
    original_filename: "",
    liked: false,
    mime_type: "",
    lifecycle_state: "active",
    ...fields,
  };
}

export function playbackEntryToQueueItem(entry: MusicPlaybackEntry): MusicQueueItem | null {
  const id = entry.track_id;
  if (!id) {
    return {
      track: musicTrack({
        title: entry.saved_title,
        artist_name: entry.track_artist ?? "",
        album_title: entry.track_album ?? "",
        lifecycle_state: "missing",
      }),
      entryId: entry.source_entry_id ?? entry.entry_id,
      savedTitle: entry.saved_title,
      available: false,
    };
  }

  return {
    track: musicTrack({
      track_id: id,
      title: entry.track_title || entry.saved_title,
      artist_name: entry.track_artist ?? "",
      album_title: entry.track_album ?? "",
      mime_type: entry.mime_type ?? "",
      duration: entry.duration,
      lifecycle_state: entry.available ? "active" : "missing",
    }),
    entryId: entry.source_entry_id ?? entry.entry_id,
    savedTitle: entry.saved_title,
    available: entry.available,
  };
}

export function nextQueueIndex(currentIndex: number, length: number, direction: 1 | -1, repeat: "off" | "all"): number | null {
  if (length <= 0) return null;
  const next = currentIndex + direction;
  if (next >= 0 && next < length) return next;
  if (repeat === "all") return direction === 1 ? 0 : length - 1;
  return null;
}
