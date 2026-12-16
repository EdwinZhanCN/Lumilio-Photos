// web/'s MusicPlayerDock: the playing track with previous, play/pause, next,
// its time, the queue, and close. Mounted once by the Shell, so it and the
// sound outlive the page that started them. It keeps the user's saved
// playback while mounted (player.ts keepPlayback).
import { cleanup, signal, Text, untracked, View } from "nsh";
import { user } from "../auth";
import { t } from "nsh/i18n";
import { Icon, IconButton } from "lumilio-ui";
import { formatMusicDuration, trackArtist, trackTitle } from "./model";
import { Slider } from "lumilio-ui/controls";
import { keepPlayback } from "./player";
import { NowPlaying } from "./NowPlaying";
import { clear, current, cycleRepeat, playerError, currentIndex, currentTime, duration, isLoading, isPlaying, move, playQueueIndex, queue, repeat, setVolume, shuffle, toggle, toggleShuffle, volume } from "./player";

export function PlayerDock() {
  const showQueue = signal(false);
  const nowPlaying = signal(false);
  // Read once: the Shell (and so the dock) exists only while someone is signed in.
  const ownerId = untracked(() => user()?.user_id);
  if (ownerId !== undefined) cleanup(keepPlayback(ownerId));
  let lastVolume = 0.8;
  return (
    <>
      {current() || isLoading() ? (
        <View role="region" accessibilityLabel={t("music.player.label")} class="border-t border-border bg-bg-raised">
          {showQueue() ? (
            <View accessibilityLabel={t("music.queue.title")} class="max-h-64 gap-0.5 border-b border-border px-4 py-2">
              {queue().length === 0 ? (
                <Text class="text-sm text-fg-muted">{t("music.queue.empty")}</Text>
              ) : (
                queue().map((item, index) => (
                  <View
                    role="button"
                    accessibilityLabel={trackTitle(item.track)}
                    accessibilityState={{ selected: index === currentIndex(), disabled: !item.available }}
                    onPress={() => item.available && playQueueIndex(index)}
                    class={`flex-row items-center gap-3 rounded-md px-2 py-1 ${index === currentIndex() ? "bg-accent-soft" : ""}`}
                  >
                    <Text class="w-6 text-xs text-fg-subtle">{String(index + 1)}</Text>
                    <Text class={`flex-1 text-sm ${item.available ? "text-fg" : "text-fg-subtle"}`}>{trackTitle(item.track)}</Text>
                    <Text class="text-xs text-fg-muted">{item.available ? formatMusicDuration(item.track.duration) : t("music.queue.unavailable")}</Text>
                  </View>
                ))
              )}
            </View>
          ) : null}
          <View class="h-16 flex-row items-center gap-3 px-4">
            <View class="min-w-0 flex-1">
              <Text class="text-sm font-medium text-fg">{current() ? trackTitle(current()!.track) : t("music.player.loading")}</Text>
              {playerError() ? (
                <Text role="alert" class="text-xs text-danger">{playerError()}</Text>
              ) : current() ? (
                <Text class="text-xs text-fg-muted">{trackArtist(current()!.track)}</Text>
              ) : null}
            </View>
            <IconButton label={t("music.player.shuffle")} icon={<Icon name="lucide/shuffle" />} pressed={shuffle()} onPress={toggleShuffle} />
            <IconButton label={t("music.player.previous")} icon={<Icon name="lucide/skip-back" />} disabled={currentIndex() <= 0 && repeat() !== "all" && !shuffle()} onPress={() => move(-1)} />
            <IconButton
              label={isPlaying() ? t("music.player.pause") : t("music.player.play")}
              icon={<Icon name={isPlaying() ? "lucide/pause" : "lucide/play"} />}
              disabled={!current()}
              onPress={toggle}
            />
            <IconButton label={t("music.player.next")} icon={<Icon name="lucide/skip-forward" />} disabled={currentIndex() >= queue().length - 1 && repeat() !== "all" && !shuffle()} onPress={() => move(1)} />
            <IconButton label={t("music.player.repeat")} icon={<Icon name={repeat() === "one" ? "lucide/repeat-1" : "lucide/repeat"} />} pressed={repeat() !== "off"} onPress={cycleRepeat} />
            <Text class="w-24 text-xs text-fg-muted">{`${formatMusicDuration(currentTime())} / ${formatMusicDuration(duration())}`}</Text>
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
            <View class="w-24">
              <Slider label={t("music.player.volume")} min={0} max={1} step={0.05} value={volume()} onChange={setVolume} />
            </View>
            <IconButton label={t("music.nowPlaying.open")} icon={<Icon name="lucide/maximize-2" />} disabled={!current()} onPress={() => nowPlaying.set(true)} />
            <IconButton label={t("music.queue.title")} icon={<Icon name="lucide/list-music" />} pressed={showQueue()} onPress={() => showQueue.set(!showQueue())} />
            <IconButton
              label={t("music.player.close")}
              icon={<Icon name="lucide/x" />}
              onPress={() => {
                showQueue.set(false);
                clear();
              }}
            />
          </View>
        </View>
      ) : null}
      <NowPlaying open={nowPlaying()} onClose={() => nowPlaying.set(false)} />
    </>
  );
}
