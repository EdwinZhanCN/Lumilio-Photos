// web/'s MusicNowPlaying (first slice), as a sheet from the dock: the playing
// track's artwork, title and artist, the time with Seek, and its lyrics. Timed
// (LRC) lines follow playback, the current one marked, and a line pressed
// seeks there; plain lyrics show as text. Not yet here: the queue section
// (the dock's queue panel serves) and the artwork colour surface.
import { effect, Image, Scroll, signal, Text, untracked, View } from "nsh";
import { t } from "nsh/i18n";
import { Slider } from "lumilio-ui/controls";
import { Sheet } from "lumilio-ui/overlays";
import { assetUrls } from "../../lib/assets";
import { api } from "../../lib/session";
import { activeLyricIndex, parseTimedLyrics } from "./lyrics";
import { formatMusicDuration, trackArtist, trackId, trackTitle } from "./model";
import { current, currentTime, duration, seek } from "./player";

export function NowPlaying(props: { open: boolean; onClose: () => void }) {
  const lyrics = signal<{ id: string; content: string } | null>(null);
  const id = () => (current() ? trackId(current()!.track) : "");
  // Fetched per track while open: another track asks again.
  effect(() => {
    const now = id();
    if (!props.open || !now || untracked(() => lyrics()?.id) === now) return;
    lyrics.set({ id: now, content: "" });
    void api.GET("/api/v1/music/tracks/{id}/lyrics", { params: { path: { id: now } } } as never).then(
      ({ data }) => lyrics()?.id === now && lyrics.set({ id: now, content: (data as { content?: string } | undefined)?.content ?? "" }),
      () => null,
    );
  });
  const content = () => (lyrics()?.id === id() ? lyrics()!.content : "");
  const timed = () => parseTimedLyrics(content());
  const active = () => activeLyricIndex(timed(), currentTime());
  return (
    <Sheet open={props.open} title={t("music.nowPlaying.label")} side="right" onClose={props.onClose}>
      {current() ? (
        <View class="flex-1 gap-4">
          <View class="size-48 self-center overflow-hidden rounded-md bg-bg-sunken">
            <Image src={assetUrls.thumbnail(id(), "medium")} accessibilityElementsHidden class="size-48" style={{ objectFit: "cover" }} />
          </View>
          <View class="gap-0.5">
            <Text class="text-base font-semibold text-fg">{trackTitle(current()!.track)}</Text>
            <Text class="text-sm text-fg-muted">{trackArtist(current()!.track)}</Text>
          </View>
          <View class="gap-1">
            <Slider label={t("music.player.seek")} min={0} max={Math.max(1, duration())} step={1} value={currentTime()} onChange={seek} />
            <Text class="text-xs text-fg-muted">{`${formatMusicDuration(currentTime())} / ${formatMusicDuration(duration())}`}</Text>
          </View>
          <Text class="text-xs font-medium text-fg-muted">{t("music.lyrics.title")}</Text>
          <Scroll class="flex-1">
            {timed().length > 0 ? (
              <View web={{ element: "ul" }} accessibilityLabel={t("music.lyrics.title")} class="gap-2">
                {timed().map((line, index) => (
                  <View
                    web={{ element: "li" }}
                    role="button"
                    accessibilityLabel={line.text || "♪"}
                    accessibilityState={{ selected: index === active() }}
                    onPress={() => seek(line.time)}
                  >
                    <Text class={index === active() ? "text-base font-medium text-accent-text" : "text-base text-fg-subtle"}>{line.text || "♪"}</Text>
                  </View>
                ))}
              </View>
            ) : (
              <Text class="text-sm text-fg">{content() || t("music.lyrics.empty")}</Text>
            )}
          </Scroll>
        </View>
      ) : (
        <Text class="text-sm text-fg-muted">{t("music.player.empty")}</Text>
      )}
    </Sheet>
  );
}
