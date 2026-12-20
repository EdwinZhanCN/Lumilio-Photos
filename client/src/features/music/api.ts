// Music (web/'s useMusic and the playback sessions of its player).
import type { components } from "lumilio-api";
import { api } from "../../lib/session";
import type { MusicAlbum, MusicArtist, MusicPlaybackEntry, MusicPlaybackSource, MusicPlaylist, MusicTrack } from "./model";

type Page<T> = { items: T[]; total: number };

async function page<T>(promise: Promise<{ data?: unknown; error?: unknown }>, what: string): Promise<Page<T>> {
  const { data, error } = await promise;
  if (!data) throw error ?? new Error(`${what} failed`);
  const body = data as { items?: T[]; total?: number };
  return { items: body.items ?? [], total: body.total ?? body.items?.length ?? 0 };
}

export const PAGE_SIZE = 50;
export const listTracks = (offset = 0, sort = "", query = "", liked = false, limit = PAGE_SIZE) =>
  page<MusicTrack>(api.GET("/api/v1/music/tracks", { params: { query: { limit, offset, liked_only: liked || undefined, sort: sort || undefined, query: query || undefined } } } as never), "tracks");
export const listPlaylists = (offset = 0) => page<MusicPlaylist>(api.GET("/api/v1/music/playlists", { params: { query: { limit: PAGE_SIZE, offset } } }), "playlists");
export const listAlbums = (offset = 0, query = "", favorites = false) =>
  page<MusicAlbum>(api.GET("/api/v1/music/albums", { params: { query: { query: query || undefined, favorites_only: favorites || undefined, limit: PAGE_SIZE, offset } } } as never), "albums");
export const listArtists = (offset = 0, query = "", favorites = false) =>
  page<MusicArtist>(api.GET("/api/v1/music/artists", { params: { query: { query: query || undefined, favorites_only: favorites || undefined, limit: PAGE_SIZE, offset } } } as never), "artists");

export async function getAlbum(id: string): Promise<MusicAlbum> {
  const { data, error } = await api.GET("/api/v1/music/albums/{id}", { params: { path: { id } } } as never);
  if (!data) throw error ?? new Error("album failed");
  return data as MusicAlbum;
}

export async function getArtist(id: string): Promise<MusicArtist & { albums?: MusicAlbum[]; tracks?: MusicTrack[] }> {
  const { data, error } = await api.GET("/api/v1/music/artists/{id}", { params: { path: { id } } } as never);
  if (!data) throw error ?? new Error("artist failed");
  return data as MusicArtist;
}

/** A Server-side queue of a source (an album, a query): web/'s playback session. */
export async function createPlaybackSession(source: MusicPlaybackSource): Promise<{ sessionId: string; total: number }> {
  const { data, error } = await api.POST("/api/v1/music/playback-sessions", { body: source });
  const body = data as components["schemas"]["MusicPlaybackSessionDTO"] | undefined;
  if (!body?.session_id) throw error ?? new Error("The music queue could not be created.");
  return { sessionId: body.session_id, total: body.total_entries ?? 0 };
}

export async function playbackEntries(sessionId: string, offset: number): Promise<Page<MusicPlaybackEntry>> {
  return page<MusicPlaybackEntry>(api.GET("/api/v1/music/playback-sessions/{id}/entries", { params: { path: { id: sessionId }, query: { limit: 200, offset } } } as never), "queue");
}

export function endPlaybackSession(sessionId: string): void {
  void api.DELETE("/api/v1/music/playback-sessions/{id}", { params: { path: { id: sessionId } } } as never).catch(() => null);
}

/** An artist's tracks, a page at a time in the chosen order (web/'s useMusicTracks with artistId). */
export const listArtistTracks = (artistId: string, offset = 0, sort = "") =>
  page<MusicTrack>(api.GET("/api/v1/music/tracks", { params: { query: { limit: PAGE_SIZE, offset, artist_id: artistId, sort: sort || undefined } } } as never), "tracks");

/** Changes a Music Album at its revision: its title, or whether it is a favourite (web/'s updateAlbum). */
export async function updateAlbum(id: string, body: components["schemas"]["MusicAlbumPatchRequestDTO"]): Promise<void> {
  const { error, response } = await api.PATCH("/api/v1/music/albums/{id}", { params: { path: { id } }, body });
  if (!response.ok) throw error;
}

/** Changes an Artist at its revision: the name, or whether it is a favourite (web/'s updateArtist). */
export async function updateArtist(id: string, body: components["schemas"]["MusicArtistPatchRequestDTO"]): Promise<void> {
  const { error, response } = await api.PATCH("/api/v1/music/artists/{id}", { params: { path: { id } }, body });
  if (!response.ok) throw error;
}

/** Likes or unlikes a track: the Asset's like (web/'s useTrackLike). */
export async function setTrackLiked(id: string, liked: boolean): Promise<void> {
  const { error, response } = await api.PUT("/api/v1/assets/{id}/like", { params: { path: { id } }, body: { liked } });
  if (!response.ok) throw error;
}

/** Rates a track zero to five stars: the Asset's rating (web/'s MusicRating). */
export async function setTrackRating(id: string, rating: number): Promise<void> {
  const { error, response } = await api.PUT("/api/v1/assets/{id}/rating", { params: { path: { id } }, body: { rating } });
  if (!response.ok) throw error;
}

/** Renames an artist at its revision (web/'s updateArtist). */
export const renameArtist = (artist: MusicArtist, displayName: string) => updateArtist(artist.artist_id, { display_name: displayName, revision: artist.revision });

export async function getTrack(id: string): Promise<MusicTrack> {
  const { data, error } = await api.GET("/api/v1/music/tracks/{id}", { params: { path: { id } } } as never);
  if (!data) throw error ?? new Error("track failed");
  return data as MusicTrack;
}

export type TrackCorrection = { title: string; artist: string; album: string; albumArtist: string; genre: string; releaseDate: string; designation: string };

/** Stores corrections as overrides at the track's revision (web/'s updateTrack); the file is never written. */
export async function correctTrack(track: MusicTrack, draft: TrackCorrection): Promise<void> {
  const { error, response } = await api.PATCH("/api/v1/music/tracks/{id}", {
    params: { path: { id: track.track_id } },
    body: {
      title: draft.title,
      artist_name: draft.artist,
      album_title: draft.album,
      album_artist_name: draft.albumArtist,
      genre: draft.genre,
      release_date: draft.releaseDate,
      designation: draft.designation,
      revision: track.revision,
    },
  } as never);
  if (!response.ok) throw error;
}

/** Drops every correction: the file's own metadata again (web/'s resetTrack). */
export async function resetTrack(track: MusicTrack): Promise<void> {
  const { error, response } = await api.POST("/api/v1/music/tracks/{id}/reset-overrides", { params: { path: { id: track.track_id } } } as never);
  if (!response.ok) throw error;
}
