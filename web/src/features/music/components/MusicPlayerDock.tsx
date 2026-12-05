import { useRef, useState } from "react";
import {
  ChevronUp,
  ListMusic,
  Pause,
  Play,
  Repeat,
  Repeat1,
  Shuffle,
  SkipBack,
  SkipForward,
  Volume2,
  VolumeX,
} from "lucide-react";
import { IconButton, Slider } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n";
import { useMusicTrack } from "../api/useMusic";
import { formatMusicDuration, trackArtist, trackTitle } from "../model/music";
import { useMusicPlayer } from "../state/MusicPlayerProvider";
import MusicArtwork from "./MusicArtwork";
import MusicLikeButton from "./MusicLikeButton";
import MusicNowPlaying, { type NowPlayingTab } from "./MusicNowPlaying";

/**
 * The player bar: 64 px, docked, full width. The app shell reserves its space.
 * Progress is the accent line along its top edge.
 */
export default function MusicPlayerDock() {
  const { t } = useI18n();
  const [expanded, setExpanded] = useState<NowPlayingTab | null>(null);
  const previousVolume = useRef(0.8);
  const {
    current,
    isPlaying,
    currentTime,
    duration,
    volume,
    repeat,
    shuffle,
    isLoading,
    error,
    toggle,
    next,
    previous,
    seek,
    setVolume,
    toggleShuffle,
    cycleRepeat,
    queue,
  } = useMusicPlayer();
  const currentQuery = useMusicTrack(current?.track.track_id);
  const displayTrack = currentQuery.data ?? current?.track;
  if (!current && queue.length === 0 && !isLoading && !error) return null;
  const max = duration > 0 ? duration : (current?.track.duration ?? 0);
  const progress = max > 0 ? Math.min(max, currentTime) : 0;
  return (
    <>
      {expanded ? (
        <MusicNowPlaying
          tab={expanded}
          onTabChange={setExpanded}
          onClose={() => setExpanded(null)}
          track={displayTrack}
        />
      ) : null}
      <section
        aria-label={t("music.player.label", "Music player")}
        className="fixed inset-x-0 bottom-0 z-overlay h-16 border-t border-border bg-bg"
      >
        <div
          aria-hidden
          className="absolute top-0 left-0 h-0.5 -translate-y-px bg-accent"
          style={{ width: `${max > 0 ? (progress / max) * 100 : 0}%` }}
        />
        <div className="grid h-full grid-cols-[minmax(0,1fr)_auto_auto] items-center gap-3 px-3 sm:px-4 md:grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)]">
          <div className="flex min-w-0 items-center gap-3">
            <MusicArtwork
              assetId={current?.track.track_id}
              alt={displayTrack ? trackTitle(displayTrack) : ""}
              size="dock"
            />
            <div className="min-w-0">
              <p className="truncate text-body font-medium">
                {isLoading
                  ? t("music.player.loading", "Preparing queue…")
                  : displayTrack
                    ? trackTitle(displayTrack)
                    : t("music.player.empty", "Nothing is playing")}
              </p>
              <p className="truncate text-caption text-fg-muted">
                {error || (displayTrack ? trackArtist(displayTrack) : "")}
              </p>
            </div>
            <span className="hidden sm:inline-flex">
              <MusicLikeButton trackId={current?.track.track_id} track={displayTrack} />
            </span>
          </div>
          <div className="flex items-center gap-1">
            <IconButton
              label={t("music.player.previous", "Previous track")}
              icon={<SkipBack fill="currentColor" />}
              onClick={previous}
            />
            <IconButton
              label={isPlaying ? t("music.player.pause", "Pause") : t("music.player.play", "Play")}
              disabled={!current?.available || isLoading}
              icon={isPlaying ? <Pause fill="currentColor" /> : <Play fill="currentColor" />}
              onClick={toggle}
            />
            <IconButton
              label={t("music.player.next", "Next track")}
              icon={<SkipForward fill="currentColor" />}
              onClick={next}
            />
          </div>
          <div className="flex items-center justify-end gap-1">
            <span className="hidden items-center gap-2 text-caption text-fg-muted tabular-nums lg:flex">
              {formatMusicDuration(progress)}
              <Slider
                className="w-32"
                aria-label={t("music.player.seek", "Seek")}
                min={0}
                max={max || 1}
                step={0.1}
                value={progress}
                disabled={!current?.available || max <= 0}
                onValueChange={seek}
              />
              <span className="text-fg-subtle">{formatMusicDuration(max)}</span>
            </span>
            <span className="hidden md:inline-flex">
              <IconButton
                label={t("music.player.repeat", "Repeat")}
                pressed={repeat !== "off"}
                icon={repeat === "one" ? <Repeat1 /> : <Repeat />}
                onClick={cycleRepeat}
              />
            </span>
            <span className="hidden md:inline-flex">
              <IconButton
                label={t("music.player.shuffle", "Shuffle")}
                pressed={shuffle}
                icon={<Shuffle />}
                onClick={toggleShuffle}
              />
            </span>
            <span className="hidden items-center gap-1 lg:flex">
              <IconButton
                label={
                  volume === 0 ? t("music.player.unmute", "Unmute") : t("music.player.mute", "Mute")
                }
                icon={volume === 0 ? <VolumeX /> : <Volume2 />}
                onClick={() => {
                  if (volume > 0) {
                    previousVolume.current = volume;
                    setVolume(0);
                  } else setVolume(previousVolume.current);
                }}
              />
              <Slider
                className="w-20"
                aria-label={t("music.player.volume", "Volume")}
                min={0}
                max={1}
                step={0.05}
                value={volume}
                onValueChange={setVolume}
              />
            </span>
            <IconButton
              label={t("music.queue.title", "Play queue")}
              pressed={expanded === "queue"}
              icon={<ListMusic />}
              onClick={() => setExpanded(expanded === "queue" ? null : "queue")}
            />
            <IconButton
              label={t("music.nowPlaying.open", "Now playing")}
              disabled={!current}
              pressed={expanded === "lyrics"}
              icon={<ChevronUp />}
              onClick={() => setExpanded(expanded === "lyrics" ? null : "lyrics")}
            />
          </div>
        </div>
      </section>
    </>
  );
}
