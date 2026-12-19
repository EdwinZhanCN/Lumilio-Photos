// web/'s MusicPlayerDock: the player bar, 64 px, docked, full width, with
// the progress as an accent line along its top edge. The track (artwork,
// title, artist or the failure, Like), then previous, play/pause and next,
// then the time and Seek (from `lg`), Repeat and Shuffle (from `md`), the
// volume (from `lg`), the queue and Now playing, each opening Now playing at
// its tab. Mounted once by the Shell, so it and the sound outlive the page
// that started them. It keeps the user's saved playback while mounted
// (player.ts keepPlayback).
import { cleanup, resource, signal, Text, untracked, View, windowSize } from "nsh";
import { t } from "nsh/i18n";
import { Icon, IconButton } from "lumilio-ui";
import { Slider } from "lumilio-ui/controls";
import { user } from "../auth";
import { getTrack } from "./api";
import { formatMusicDuration, trackArtist, trackTitle } from "./model";
import { LikeButton, MusicArtwork } from "./MusicParts";
import { NowPlaying, type NowPlayingTab } from "./NowPlaying";
import {
  current,
  currentTime,
  cycleRepeat,
  duration,
  isLoading,
  isPlaying,
  keepPlayback,
  next,
  playerError,
  previous,
  queue,
  repeat,
  seek,
  setVolume,
  shuffle,
  toggle,
  toggleShuffle,
  volume,
} from "./player";

export function PlayerDock() {
  const expanded = signal<NowPlayingTab | null>(null);
  // Read once: the Shell (and so the dock) exists only while someone is signed in.
  const ownerId = untracked(() => user()?.user_id);
  if (ownerId !== undefined) cleanup(keepPlayback(ownerId));
  let lastVolume = 0.8;
  // The playing track's own record (its like and rating), as web/'s useMusicTrack.
  const detail = resource(() => current()?.track.track_id || null, (id) => getTrack(id));
  const displayTrack = () => {
    const playing = current()?.track;
    const loaded = detail();
    return loaded && playing && loaded.track_id === playing.track_id ? loaded : playing;
  };
  const seeking = signal<number | null>(null);
  const max = () => (duration() > 0 ? duration() : (current()?.track.duration ?? 0));
  const progress = () => (max() > 0 ? Math.min(max(), seeking() ?? currentTime()) : 0);
  const seekable = () => Boolean(current()?.available) && max() > 0;
  const width = () => windowSize().width;
  const shown = () => Boolean(current()) || queue().length > 0 || isLoading() || Boolean(playerError());
  return (
    <>
      <If when={shown() ? expanded() : null}>
        {(tab) => (
          <NowPlaying
            tab={tab()}
            onTabChange={(next) => expanded.set(next)}
            onClose={() => expanded.set(null)}
            track={displayTrack()}
          />
        )}
      </If>
      <If when={shown()}>
        <View role="region" accessibilityLabel={t("music.player.label")} class="relative h-16 border-t border-border bg-bg">
          <View
            accessibilityElementsHidden
            class="absolute left-0 h-0.5 bg-accent"
            style={{ top: -1, width: `${max() > 0 ? (progress() / max()) * 100 : 0}%` }}
          />
          <View class={`h-full flex-row items-center gap-3 ${width() >= 640 ? "px-4" : "px-3"}`}>
            <View class="min-w-0 flex-1 flex-row items-center gap-3">
              <MusicArtwork assetId={current()?.track.track_id} alt={displayTrack() ? trackTitle(displayTrack()!) : ""} size="dock" />
              <View class="min-w-0 flex-1">
                <Text class="truncate text-sm font-medium text-fg">
                  {isLoading() ? t("music.player.loading") : displayTrack() ? trackTitle(displayTrack()!) : t("music.player.empty")}
                </Text>
                <Text role={playerError() ? "alert" : undefined} class={`truncate text-xs ${playerError() ? "text-danger" : "text-fg-muted"}`}>
                  {playerError() || (displayTrack() ? trackArtist(displayTrack()!) : "")}
                </Text>
              </View>
              <If when={width() >= 640}>
                <LikeButton track={displayTrack()} />
              </If>
            </View>
            <View class="flex-row items-center gap-1">
              <IconButton label={t("music.player.previous")} icon={<Icon name="lucide/skip-back" />} onPress={previous} />
              <IconButton
                label={isPlaying() ? t("music.player.pause") : t("music.player.play")}
                icon={<Icon name={isPlaying() ? "lucide/pause" : "lucide/play"} />}
                disabled={!current()?.available || isLoading()}
                onPress={toggle}
              />
              <IconButton label={t("music.player.next")} icon={<Icon name="lucide/skip-forward" />} onPress={next} />
            </View>
            <View class={`flex-row items-center justify-end gap-1 ${width() >= 768 ? "min-w-0 flex-1" : ""}`}>
              <If when={width() >= 1024}>
                <View class="flex-row items-center gap-2">
                  <Text class="text-xs tabular-nums text-fg-muted">{formatMusicDuration(progress())}</Text>
                  <View class="w-32">
                    <Slider
                      label={t("music.player.seek")}
                      min={0}
                      max={max() || 1}
                      step={0.1}
                      value={progress()}
                      onChange={(value) => seekable() && seeking.set(value)}
                      onChangeEnd={(value) => {
                        seeking.set(null);
                        if (seekable()) seek(value);
                      }}
                    />
                  </View>
                  <Text class="text-xs tabular-nums text-fg-subtle">{formatMusicDuration(max())}</Text>
                </View>
              </If>
              <If when={width() >= 768}>
                <View class="flex-row items-center gap-1">
                  <IconButton label={t("music.player.repeat")} pressed={repeat() !== "off"} icon={<Icon name={repeat() === "one" ? "lucide/repeat-1" : "lucide/repeat"} />} onPress={cycleRepeat} />
                  <IconButton label={t("music.player.shuffle")} pressed={shuffle()} icon={<Icon name="lucide/shuffle" />} onPress={toggleShuffle} />
                </View>
              </If>
              <If when={width() >= 1024}>
                <View class="flex-row items-center gap-1">
                  <IconButton
                    label={volume() === 0 ? t("music.player.unmute") : t("music.player.mute")}
                    icon={<Icon name={volume() === 0 ? "lucide/volume-x" : "lucide/volume-2"} />}
                    onPress={() => {
                      if (volume() > 0) {
                        lastVolume = volume();
                        setVolume(0);
                      } else setVolume(lastVolume);
                    }}
                  />
                  <View class="w-20">
                    <Slider label={t("music.player.volume")} min={0} max={1} step={0.05} value={volume()} onChange={setVolume} />
                  </View>
                </View>
              </If>
              <IconButton
                label={t("music.queue.title")}
                pressed={expanded() === "queue"}
                icon={<Icon name="lucide/list-music" />}
                onPress={() => expanded.set(expanded() === "queue" ? null : "queue")}
              />
              <IconButton
                label={t("music.nowPlaying.open")}
                disabled={!current()}
                pressed={expanded() === "lyrics"}
                icon={<Icon name="lucide/chevron-up" />}
                onPress={() => expanded.set(expanded() === "lyrics" ? null : "lyrics")}
              />
            </View>
          </View>
        </View>
      </If>
    </>
  );
}
