// web/'s MusicNowPlaying: the Now playing moment between the top bar and the
// player bar, over the whole width. Large artwork on the media surround with
// the title, artist, Like, Seek, the transport and the rating in on-media
// colours; beside it (below it under `lg`) a `bg` panel with the Lyrics and
// Play queue tabs: the lyrics follow playback, the queue is a table (a row
// plays, × removes) with Close player under it. Escape closes it. It is
// static: nothing loops, pulses or turns.
//
// web/ tints the surround with the artwork's average colour (guarded to
// 4.5:1 for light text). Sampling the picture's pixels needs a host port that
// does not exist yet, so the surround is web/'s own fallback for artwork that
// cannot carry light text: `media-surround`.
import { Overlay, Scroll, signal, Text, View, windowSize } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { t } from "nsh/i18n";
import { Button, Icon, IconButton } from "lumilio-ui";
import { Slider, Table, TableBody, TableCell, TableHead, TableHeaderCell, TableRow, Tabs } from "lumilio-ui/controls";
import { MusicLyrics } from "./LyricsEditor";
import { formatMusicDuration, trackArtist, trackTitle, type MusicTrack } from "./model";
import { LikeButton, MusicArtwork, MusicRating } from "./MusicParts";
import {
  clear,
  current,
  currentIndex,
  currentTime,
  cycleRepeat,
  duration,
  isLoading,
  isPlaying,
  next,
  playQueueIndex,
  previous,
  queue,
  removeQueueIndex,
  repeat,
  seek,
  shuffle,
  toggle,
  toggleShuffle,
} from "./player";

export type NowPlayingTab = "lyrics" | "queue";

/** The top bar's and the player bar's heights: Now playing fills what is between. */
const TOP_BAR = 48;
const PLAYER_BAR = 64;

/** The play queue as a table. Choosing a row plays it; the playing row takes `accent-soft`. */
export function MusicQueue() {
  return (
    <If when={queue().length > 0} else={<Text class="text-sm text-fg-muted">{t("music.queue.empty")}</Text>}>
      <Table density="compact" label={t("music.queue.title")}>
        <TableHead>
          <TableRow header>
            <TableHeaderCell align="right" width={48}>
              {t("music.columns.number")}
            </TableHeaderCell>
            <TableHeaderCell>{t("music.columns.track")}</TableHeaderCell>
            <TableHeaderCell align="right" width={64}>
              {t("music.columns.time")}
            </TableHeaderCell>
            {/* web/'s head here is read by screen readers only ("Remove from queue"). */}
            <TableHeaderCell width={40}>{""}</TableHeaderCell>
          </TableRow>
        </TableHead>
        <TableBody>
          <Each of={queue()} key={(item, index) => `${item.entryId ?? item.track.track_id}-${index}`}>
            {(item, index) => {
              const playing = () => index() === currentIndex();
              return (
                <TableRow selected={playing()} label={trackTitle(item().track)} onPress={item().available ? () => playQueueIndex(index()) : undefined}>
                  <TableCell width={48} numeric muted>
                    {String(index() + 1)}
                  </TableCell>
                  <TableCell>
                    <View class="min-w-0">
                      <Text class={`truncate text-sm font-medium ${playing() ? "text-accent-text" : "text-fg"}`}>{trackTitle(item().track)}</Text>
                      <Text class="truncate text-xs text-fg-muted">{item().available ? trackArtist(item().track) : t("music.queue.unavailable")}</Text>
                    </View>
                  </TableCell>
                  <TableCell width={64} numeric muted>
                    {formatMusicDuration(item().track.duration)}
                  </TableCell>
                  <TableCell width={40} interactive>
                    <IconButton size="sm" label={t("music.queue.remove")} icon={<Icon name="lucide/x" />} onPress={() => removeQueueIndex(index())} />
                  </TableCell>
                </TableRow>
              );
            }}
          </Each>
        </TableBody>
      </Table>
    </If>
  );
}

export function NowPlaying(props: { tab: NowPlayingTab; onTabChange: (tab: NowPlayingTab) => void; onClose: () => void; track?: MusicTrack }) {
  const wide = () => windowSize().width >= 1024;
  const padded = () => (windowSize().width >= 640 ? "p-6" : "p-4");
  const seeking = signal<number | null>(null);
  const max = () => (duration() > 0 ? duration() : (current()?.track.duration ?? 0));
  const progress = () => (max() > 0 ? Math.min(max(), seeking() ?? currentTime()) : 0);
  const seekable = () => Boolean(current()?.available) && max() > 0;

  const player = (): JSX.Element => (
    <View class={`min-w-0 gap-4 ${padded()} ${wide() ? "flex-1" : ""}`}>
      <View class="flex-row">
        <IconButton onMedia label={t("music.nowPlaying.close")} icon={<Icon name="lucide/chevron-down" />} onPress={props.onClose} />
      </View>
      <View class={`w-full gap-4 self-center ${wide() ? "my-auto max-w-sm" : "max-w-xs"}`}>
        <MusicArtwork assetId={current()?.track.track_id} alt={props.track ? trackTitle(props.track) : ""} size="now" class="bg-on-media-hover" />
        <View class="flex-row items-start justify-between gap-3">
          <View class="min-w-0 flex-1">
            <Text role="header" accessibilityLevel={2} class="truncate text-xl font-semibold text-on-media">
              {props.track ? trackTitle(props.track) : ""}
            </Text>
            <Text class="truncate text-sm text-on-media-muted">{props.track ? trackArtist(props.track) : ""}</Text>
          </View>
          <LikeButton track={props.track} onMedia />
        </View>
        <View class="gap-1">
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
          <View class="flex-row justify-between">
            <Text class="text-xs tabular-nums text-on-media-muted">{formatMusicDuration(progress())}</Text>
            <Text class="text-xs tabular-nums text-on-media-muted">{formatMusicDuration(max())}</Text>
          </View>
        </View>
        <View class="flex-row items-center justify-between">
          <IconButton onMedia label={t("music.player.shuffle")} pressed={shuffle()} icon={<Icon name="lucide/shuffle" />} onPress={toggleShuffle} />
          <View class="flex-row items-center gap-1">
            <IconButton onMedia label={t("music.player.previous")} icon={<Icon name="lucide/skip-back" />} onPress={previous} />
            <IconButton
              onMedia
              label={isPlaying() ? t("music.player.pause") : t("music.player.play")}
              disabled={!current()?.available || isLoading()}
              icon={<Icon name={isPlaying() ? "lucide/pause" : "lucide/play"} />}
              onPress={toggle}
            />
            <IconButton onMedia label={t("music.player.next")} icon={<Icon name="lucide/skip-forward" />} onPress={next} />
          </View>
          <IconButton onMedia label={t("music.player.repeat")} pressed={repeat() !== "off"} icon={<Icon name={repeat() === "one" ? "lucide/repeat-1" : "lucide/repeat"} />} onPress={cycleRepeat} />
        </View>
        <If when={props.track}>{(track) => <MusicRating track={track()} onMedia />}</If>
      </View>
    </View>
  );

  const panel = (): JSX.Element => (
    <View class="gap-4 bg-bg p-4" style={wide() ? { width: 420 } : undefined}>
      <Tabs
        label={t("music.nowPlaying.sections")}
        value={props.tab}
        onChange={(value) => props.onTabChange(value as NowPlayingTab)}
        options={[
          { value: "lyrics", title: t("music.lyrics.title") },
          { value: "queue", title: t("music.queue.title") },
        ]}
      />
      <If when={props.tab === "queue"} else={<MusicLyrics trackId={current()?.track.track_id} currentTime={currentTime()} onSeek={seek} />}>
        <View class="gap-4">
          <MusicQueue />
          <View class="flex-row">
            <Button
              variant="ghost"
              size="sm"
              label={t("music.player.close")}
              onPress={() => {
                clear();
                props.onClose();
              }}
            />
          </View>
        </View>
      </If>
    </View>
  );

  return (
    <Overlay onCancel={props.onClose} style={{ pointerEvents: "box-none" }}>
      <View
        role="region"
        accessibilityLabel={t("music.nowPlaying.label")}
        class="bg-media-surround"
        style={{ marginTop: TOP_BAR, width: windowSize().width, height: Math.max(0, windowSize().height - TOP_BAR - PLAYER_BAR), pointerEvents: "auto" }}
      >
        <If
          when={wide()}
          else={
            <Scroll class="min-h-0 flex-1">
              {player()}
              {panel()}
            </Scroll>
          }
        >
          <View class="min-h-0 flex-1 flex-row">
            <Scroll class="min-h-0 min-w-0 flex-1">{player()}</Scroll>
            <Scroll class="min-h-0 shrink-0 bg-bg" style={{ width: 420 }}>
              {panel()}
            </Scroll>
          </View>
        </If>
      </View>
    </Overlay>
  );
}
