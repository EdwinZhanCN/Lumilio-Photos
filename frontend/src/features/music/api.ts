// Music (web/'s useMusic and the playback sessions of its player).
import type { components } from "lumilio-api";
import { api } from "../../lib/session";
import type { MusicAlbum, MusicArtist, MusicPlaybackEntry, MusicPlaybackSource, MusicTrack } from "./model";

type Page<T> = { items: T[]; total: number };

async function page<T>(promise: Promise<{ data?: unknown; error?: unknown }>, what: string): Promise<Page<T>> {
  const { data, error } = await promise;
  if (!data) throw error ?? new Error(`${what} failed`);
  const body = data as { items?: T[]; total?: number };
  return { items: body.items ?? [], total: body.total ?? body.items?.length ?? 0 };
}

export const listTracks = (offset = 0, sort = "", query = "") =>
  page<MusicTrack>(api.GET("/api/v1/music/tracks", { params: { query: { limit: 100, offset, sort: sort || undefined, query: query || undefined } } } as never), "tracks");
export const listAlbums = (offset = 0) => page<MusicAlbum>(api.GET("/api/v1/music/albums", { params: { query: { limit: 60, offset } } } as never), "albums");
export const listArtists = (offset = 0) => page<MusicArtist>(api.GET("/api/v1/music/artists", { params: { query: { limit: 100, offset } } } as never), "artists");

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

/** An artist's tracks (web/'s useMusicTracks with artistId). */
export const listArtistTracks = (artistId: string, offset = 0) =>
  page<MusicTrack>(api.GET("/api/v1/music/tracks", { params: { query: { limit: 100, offset, artist_id: artistId } } } as never), "tracks");

/** Renames an artist at its revision (web/'s updateArtist). */
export async function renameArtist(artist: MusicArtist, displayName: string): Promise<void> {
  const { error, response } = await api.PATCH("/api/v1/music/artists/{id}", { params: { path: { id: artist.artist_id } }, body: { display_name: displayName, revision: artist.revision } } as never);
  if (!response.ok) throw error;
}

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
    body: { title: draft.title, artist_name: draft.artist, album_title: draft.album, album_artist_name: draft.albumArtist, genre: draft.genre, release_date: draft.releaseDate, designation: draft.designation, revision: track.revision },
  } as never);
  if (!response.ok) throw error;
}

/** Drops every correction: the file's own metadata again (web/'s resetTrack). */
export async function resetTrack(track: MusicTrack): Promise<void> {
  const { error, response } = await api.POST("/api/v1/music/tracks/{id}/reset-overrides", { params: { path: { id: track.track_id } } } as never);
  if (!response.ok) throw error;
}
