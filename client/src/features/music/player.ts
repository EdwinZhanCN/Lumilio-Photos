// web/'s MusicPlayerProvider as module state: one queue and one AudioPlayer
// for the whole signed-in app, so playback survives navigation (the Shell
// mounts the dock once). A source (an album) becomes a Server playback
// session whose entries are the queue; playTracks plays a list as given.
// Shuffle picks another available track at random; repeat cycles off → all
// (the queue wraps) → one (the track restarts); volume is 0–1. The queue,
// the track and its position, volume, repeat and shuffle are saved per user
// every 3 s (web/'s playbackStorage, through nsh's Storage) and restored
// paused at sign-in; Play resumes at the saved position.
import { AudioPlayer, signal, Storage } from "nsh";
import { readPlayback, serializePlayback } from "./playbackStorage";
import { assetUrls, refreshMediaToken } from "../../lib/assets";
import { createPlaybackSession, endPlaybackSession, playbackEntries } from "./api";
import { nextQueueIndex, playbackEntryToQueueItem, trackId, type MusicPlaybackSource, type MusicQueueItem, type MusicTrack } from "./model";

export const queue = signal<MusicQueueItem[]>([]);
export const currentIndex = signal(-1);
export const isPlaying = signal(false);
export const isLoading = signal(false);
export const currentTime = signal(0);
export const duration = signal(0);
export const playerError = signal("");
export type RepeatMode = "off" | "all" | "one";
export const repeat = signal<RepeatMode>("off");
export const shuffle = signal(false);
export const volume = signal(0.8);
export const current = () => queue()[currentIndex()] ?? null;

let player: AudioPlayer | null = null;
let unsubscribe: (() => void)[] = [];
let sessionId: string | undefined;
let request = 0;

function release() {
  unsubscribe.forEach((off) => off());
  unsubscribe = [];
  player?.pause();
  player?.dispose();
  player = null;
}

/** Loads and plays the queue's item at `index` (the next available one onwards). */
async function start(index: number, at = 0) {
  release();
  const item = queue()[index];
  currentIndex.set(index);
  currentTime.set(at);
  duration.set(item?.track.duration ?? 0);
  if (!item || !item.available || !trackId(item.track)) {
    isPlaying.set(false);
    return;
  }
  await refreshMediaToken();
  let next: AudioPlayer;
  try {
    next = new AudioPlayer(assetUrls.webAudio(trackId(item.track)), { volume: volume() });
  } catch (error) {
    playerError.set(String((error as { message?: string; code?: string })?.code ?? error));
    isPlaying.set(false);
    return;
  }
  player = next;
  if (at > 0) next.seek(at);
  unsubscribe = [
    next.on("load", ({ duration: seconds }) => Number.isFinite(seconds) && duration.set(seconds)),
    next.on("progress", ({ currentTime: at }) => currentTime.set(at)),
    next.on("end", () => {
      if (repeat() !== "one") return move(1);
      next.seek(0);
      void next.play().catch(() => isPlaying.set(false));
    }),
    next.on("error", (error) => {
      playerError.set(error.message ?? "");
      isPlaying.set(false);
    }),
  ];
  isPlaying.set(true);
  await next.play().catch((error: { message?: string }) => {
    if (player !== next) return;
    playerError.set(error?.message ?? "");
    isPlaying.set(false);
  });
}

export function playTracks(tracks: MusicTrack[], selectedIndex = 0) {
  if (!tracks.length || tracks.some((track) => !trackId(track))) return;
  request++;
  sessionId = undefined;
  queue.set(tracks.map((track) => ({ track, available: true })));
  void start(Math.max(0, Math.min(selectedIndex, tracks.length - 1)));
}

/**
 * web/'s playSource: the Server's queue of the source, all its pages, then
 * the selected track (a playlist's entry, when a track is in it twice).
 */
export async function playSource(source: MusicPlaybackSource, selected?: MusicTrack, entryId?: string) {
  const mine = ++request;
  isLoading.set(true);
  playerError.set("");
  try {
    const session = await createPlaybackSession(source);
    const items = [];
    while (items.length === 0 || items.length < session.total) {
      const pageOf = await playbackEntries(session.sessionId, items.length);
      if (pageOf.items.length === 0) break;
      items.push(...pageOf.items);
      if (mine !== request) return;
    }
    if (mine !== request) return;
    if (sessionId) endPlaybackSession(sessionId);
    sessionId = session.sessionId;
    const list = items.map(playbackEntryToQueueItem).filter((item): item is MusicQueueItem => item !== null);
    queue.set(list);
    const at = selected
      ? Math.max(
          0,
          list.findIndex((item) => (entryId ? item.entryId === entryId : trackId(item.track) === trackId(selected))),
        )
      : 0;
    await start(at);
  } catch (error) {
    if (mine === request) playerError.set(error instanceof Error ? error.message : "The music queue could not be loaded.");
  } finally {
    if (mine === request) isLoading.set(false);
  }
}

/** web/'s move: shuffle picks another available track; otherwise the next available one, wrapping when repeating all. */
export function move(direction: 1 | -1) {
  const items = queue();
  if (items.length === 0) return;
  if (shuffle()) {
    const available = items.map((item, index) => (item.available && index !== currentIndex() ? index : -1)).filter((index) => index >= 0);
    if (available.length > 0) return void start(available[Math.floor(Math.random() * available.length)]!);
  }
  let index = nextQueueIndex(currentIndex(), items.length, direction, repeat() === "all" ? "all" : "off");
  let inspected = 0;
  while (index !== null && inspected < items.length && !items[index]?.available) {
    index = nextQueueIndex(index, items.length, direction, "off");
    inspected += 1;
  }
  if (index === null || !items[index]?.available) {
    release();
    isPlaying.set(false);
    return;
  }
  void start(index);
}

export const toggleShuffle = () => shuffle.set(!shuffle());
export const cycleRepeat = () => repeat.set(repeat() === "off" ? "all" : repeat() === "all" ? "one" : "off");
export function setVolume(next: number) {
  volume.set(Math.min(1, Math.max(0, next)));
  if (player) player.volume = volume();
}

export function toggle() {
  if (!player) {
    // A restored queue resumes where it was saved.
    if (current()) void start(currentIndex(), currentTime());
    return;
  }
  if (isPlaying()) {
    player.pause();
    isPlaying.set(false);
  } else {
    isPlaying.set(true);
    void player.play().catch(() => isPlaying.set(false));
  }
}

export function seek(seconds: number) {
  player?.seek(Math.max(0, seconds));
  currentTime.set(Math.max(0, seconds));
}

export function playQueueIndex(index: number) {
  void start(index);
}

export const next = () => move(1);
export const previous = () => move(-1);

/**
 * web/'s removeQueueIndex: the entry leaves the queue. Removing the playing
 * one plays the entry that takes its place, if it was playing.
 */
export function removeQueueIndex(index: number) {
  const items = queue();
  if (!items[index]) return;
  const playing = currentIndex();
  const rest = items.filter((_, position) => position !== index);
  queue.set(rest);
  if (rest.length === 0) return clear();
  const nextIndex = Math.max(0, Math.min(rest.length - 1, playing - (index < playing ? 1 : 0)));
  if (index === playing) {
    const wasPlaying = isPlaying();
    release();
    isPlaying.set(false);
    if (wasPlaying) void start(nextIndex);
    else {
      currentIndex.set(nextIndex);
      currentTime.set(0);
      duration.set(rest[nextIndex]?.track.duration ?? 0);
    }
  } else currentIndex.set(nextIndex);
}

/** web/'s enqueue: the track goes to the end of the queue; nothing starts. */
export function enqueue(track: MusicTrack) {
  if (!trackId(track)) return;
  queue.set([...queue(), { track, available: true }]);
}

/** Stops playback and forgets the queue and its failure (the dock closes). */
export function clear() {
  request++;
  release();
  playerError.set("");
  isLoading.set(false);
  if (sessionId) endPlaybackSession(sessionId);
  sessionId = undefined;
  queue.set([]);
  currentIndex.set(-1);
  isPlaying.set(false);
  currentTime.set(0);
  duration.set(0);
}

const storageKey = (ownerId: number) => `lumilio:music:playback:v1:${ownerId}`;

/** web/'s saved playback: restores the user's queue (paused), then saves it every 3 s; returns the stop. */
export function keepPlayback(ownerId: number): () => void {
  let stopped = false;
  void Storage.getItem(storageKey(ownerId)).then(
    (raw) => {
      const saved = readPlayback(raw);
      if (stopped || !saved || queue().length > 0) return;
      queue.set(saved.queue);
      currentIndex.set(saved.currentIndex);
      currentTime.set(saved.currentTime);
      volume.set(saved.volume);
      repeat.set(saved.repeat);
      shuffle.set(saved.shuffle);
    },
    () => null,
  );
  const save = () =>
    void Storage.setItem(
      storageKey(ownerId),
      serializePlayback({ queue: queue(), currentIndex: Math.max(0, currentIndex()), currentTime: currentTime(), volume: volume(), repeat: repeat(), shuffle: shuffle() }),
    ).catch(() => null);
  const timer = setInterval(save, 3000);
  return () => {
    stopped = true;
    clearInterval(timer);
    save();
  };
}
