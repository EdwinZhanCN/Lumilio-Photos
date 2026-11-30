import { useEffect, useMemo, useRef, useState } from "react";
import {
  ChevronDown,
  Pause,
  Play,
  Repeat,
  Repeat1,
  Shuffle,
  SkipBack,
  SkipForward,
} from "lucide-react";
import { Button, IconButton, Slider, TabPanel, Tabs, cx } from "@lumilio/ui";
import { assetUrls } from "@/lib/assets/assetUrls";
import { useI18n } from "@/lib/i18n";
import {
  guardArtworkColor,
  rgbCss,
  sampleArtworkColor,
  type ArtworkSurface,
  type Rgb,
} from "../model/artworkTone";
import { formatMusicDuration, trackArtist, trackTitle, type MusicTrack } from "../model/music";
import { useMusicPlayer } from "../state/MusicPlayerProvider";
import MusicArtwork from "./MusicArtwork";
import MusicLikeButton from "./MusicLikeButton";
import MusicLyrics from "./MusicLyrics";
import MusicQueue from "./MusicQueue";
import MusicRating from "./MusicRating";

export type NowPlayingTab = "lyrics" | "queue";

/** The surface the artwork colour yields: a tinted background, a scrim over it, or neither. */
function useArtworkSurface(assetId?: string): ArtworkSurface | null {
  const [sampled, setSampled] = useState<{ id?: string; rgb: Rgb | null }>({ rgb: null });
  useEffect(() => {
    if (!assetId) return;
    let cancelled = false;
    void sampleArtworkColor(assetUrls.getThumbnailUrl(assetId, "small")).then((rgb) => {
      if (!cancelled) setSampled({ id: assetId, rgb });
    });
    return () => {
      cancelled = true;
    };
  }, [assetId]);
  return useMemo(
    () => (sampled.id === assetId && sampled.rgb ? guardArtworkColor(sampled.rgb) : null),
    [assetId, sampled],
  );
}

/**
 * The Now playing moment: large artwork on a background taken from it, with
 * lyrics and the queue docked beside. It is static: nothing loops, pulses, or
 * turns. Light text on the colour is guarded to 4.5:1 (see `guardArtworkColor`).
 */
export default function MusicNowPlaying({
  tab,
  onTabChange,
  onClose,
  track,
}: {
  tab: NowPlayingTab;
  onTabChange: (tab: NowPlayingTab) => void;
  onClose: () => void;
  track?: MusicTrack;
}) {
  const { t } = useI18n();
  const {
    current,
    isPlaying,
    isLoading,
    currentTime,
    duration,
    repeat,
    shuffle,
    toggle,
    next,
    previous,
    seek,
    toggleShuffle,
    cycleRepeat,
    clear,
  } = useMusicPlayer();
  const closeRef = useRef<HTMLButtonElement>(null);
  const trackIdValue = current?.track.track_id;
  const surface = useArtworkSurface(trackIdValue);
  useEffect(() => {
    const opener = document.activeElement as HTMLElement | null;
    closeRef.current?.focus();
    return () => opener?.focus?.();
  }, []);
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape" && !event.defaultPrevented) onClose();
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [onClose]);

  const max = duration > 0 ? duration : (current?.track.duration ?? 0);
  const progress = max > 0 ? Math.min(max, currentTime) : 0;
  const painted = surface?.color ?? null;
  return (
    <section
      aria-label={t("music.nowPlaying.label", "Now playing")}
      className={cx(
        "fixed inset-x-0 top-12 bottom-16 z-overlay flex flex-col overflow-y-auto text-on-media lg:flex-row lg:overflow-hidden",
        painted ? "" : "bg-media-surround",
      )}
      style={painted ? { backgroundColor: rgbCss(painted) } : undefined}
    >
      {surface?.scrim ? (
        <div aria-hidden className="pointer-events-none absolute inset-0 bg-scrim" />
      ) : null}
      <div className="relative flex min-w-0 flex-1 flex-col gap-4 p-4 sm:p-6 lg:overflow-y-auto">
        <div>
          <IconButton
            ref={closeRef}
            onMedia
            label={t("music.nowPlaying.close", "Close Now playing")}
            icon={<ChevronDown />}
            onClick={onClose}
          />
        </div>
        <div className="mx-auto flex w-full max-w-xs flex-col gap-4 lg:my-auto lg:max-w-sm">
          <MusicArtwork
            assetId={trackIdValue}
            alt={track ? trackTitle(track) : ""}
            size="now"
            className="bg-on-media-hover"
          />
          <div className="flex items-start justify-between gap-3">
            <div className="min-w-0">
              <h2 className="truncate text-page">{track ? trackTitle(track) : ""}</h2>
              <p className="truncate text-body text-on-media-muted">
                {track ? trackArtist(track) : ""}
              </p>
            </div>
            <MusicLikeButton trackId={trackIdValue} track={track} onMedia />
          </div>
          <div className="flex flex-col gap-1">
            <Slider
              aria-label={t("music.player.seek", "Seek")}
              min={0}
              max={max || 1}
              step={0.1}
              value={progress}
              disabled={!current?.available || max <= 0}
              onValueChange={seek}
            />
            <div className="flex justify-between text-caption text-on-media-muted tabular-nums">
              <span>{formatMusicDuration(progress)}</span>
              <span>{formatMusicDuration(max)}</span>
            </div>
          </div>
          <div className="flex items-center justify-between">
            <IconButton
              onMedia
              label={t("music.player.shuffle", "Shuffle")}
              pressed={shuffle}
              icon={<Shuffle />}
              onClick={toggleShuffle}
            />
            <div className="flex items-center gap-1">
              <IconButton
                onMedia
                label={t("music.player.previous", "Previous track")}
                icon={<SkipBack fill="currentColor" />}
                onClick={previous}
              />
              <IconButton
                onMedia
                label={
                  isPlaying ? t("music.player.pause", "Pause") : t("music.player.play", "Play")
                }
                disabled={!current?.available || isLoading}
                icon={isPlaying ? <Pause fill="currentColor" /> : <Play fill="currentColor" />}
                onClick={toggle}
              />
              <IconButton
                onMedia
                label={t("music.player.next", "Next track")}
                icon={<SkipForward fill="currentColor" />}
                onClick={next}
              />
            </div>
            <IconButton
              onMedia
              label={t("music.player.repeat", "Repeat")}
              pressed={repeat !== "off"}
              icon={repeat === "one" ? <Repeat1 /> : <Repeat />}
              onClick={cycleRepeat}
            />
          </div>
          {track ? <MusicRating track={track} onMedia /> : null}
        </div>
      </div>
      <div className="relative flex min-h-0 flex-col gap-4 bg-bg p-4 text-fg lg:w-105 lg:shrink-0 lg:overflow-y-auto">
        <Tabs
          idPrefix="now-playing"
          aria-label={t("music.nowPlaying.sections", "Now playing sections")}
          value={tab}
          onValueChange={(value) => onTabChange(value as NowPlayingTab)}
          tabs={[
            { value: "lyrics", label: t("music.lyrics.title", "Lyrics") },
            { value: "queue", label: t("music.queue.title", "Play queue") },
          ]}
        />
        <TabPanel idPrefix="now-playing" value="lyrics" active={tab}>
          <MusicLyrics
            key={trackIdValue}
            trackId={trackIdValue}
            currentTime={currentTime}
            onSeek={seek}
          />
        </TabPanel>
        <TabPanel idPrefix="now-playing" value="queue" active={tab} className="flex flex-col gap-4">
          <MusicQueue />
          <div>
            <Button
              variant="ghost"
              size="sm"
              onClick={() => {
                clear();
                onClose();
              }}
            >
              {t("music.player.close", "Close player")}
            </Button>
          </div>
        </TabPanel>
      </div>
    </section>
  );
}
