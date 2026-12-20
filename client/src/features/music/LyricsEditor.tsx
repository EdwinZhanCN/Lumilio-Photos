// web/'s MusicLyrics: a track's lyrics, plain text or LRC. Editable on the
// track page (saved at the lyrics' revision, with the quiet result under it);
// in Now playing timed lines follow playback, the current one in
// `accent-text`, and a line pressed seeks there; plain lyrics show as text.
import { computed, resource, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, Pressable, Spinner, TextArea } from "lumilio-ui";
import { api } from "../../lib/session";
import { activeLyricIndex, parseTimedLyrics } from "./lyrics";
import { FeedbackLine, musicFeedback } from "./MusicParts";

type Lyrics = { content: string; revision: number };

export function MusicLyrics(props: { trackId?: string; editable?: boolean; currentTime?: number; onSeek?: (seconds: number) => void }) {
  const lyrics = resource(
    () => props.trackId || null,
    async (id): Promise<Lyrics> => {
      const { data, response } = await api.GET("/api/v1/music/tracks/{id}/lyrics", { params: { path: { id } } });
      // No lyrics yet is an empty text at revision 0.
      if (!data && response.status !== 404) throw new Error("lyrics failed");
      return { content: data?.content ?? "", revision: data?.revision ?? 0 };
    },
  );
  const draft = signal<{ id: string; content: string } | null>(null);
  const content = () => {
    const own = draft();
    return own && own.id === props.trackId ? own.content : (lyrics()?.content ?? "");
  };
  const timed = computed(() => parseTimedLyrics(lyrics()?.content ?? ""));
  const active = () => activeLyricIndex(timed(), props.currentTime ?? 0);
  const feedback = musicFeedback();
  const save = () => {
    const id = props.trackId;
    if (!id) return;
    void feedback.run(async () => {
      const { error, response } = await api.PUT("/api/v1/music/tracks/{id}/lyrics", { params: { path: { id } }, body: { content: content(), revision: lyrics()?.revision ?? 0 } });
      if (!response.ok) throw error;
      draft.set(null);
      lyrics.refetch();
    });
  };
  return (
    <View class="gap-3">
      <If when={lyrics.loading() && lyrics() === undefined}>
        <Spinner label={t("common.loading")} />
      </If>
      <If when={Boolean(lyrics.error())}>
        <View class="flex-row items-center gap-3">
          <Text role="alert" class="text-sm text-danger">
            {t("music.lyrics.loadError")}
          </Text>
          <Button size="sm" label={t("common.retry")} onPress={() => lyrics.refetch()} />
        </View>
      </If>
      <If when={lyrics() !== undefined && !lyrics.error()}>
        <If
          when={props.editable}
          else={
            <If
              when={timed().length > 0}
              else={
                <View selectable>
                  <Text class="text-sm text-fg">{lyrics()?.content || t("music.lyrics.empty")}</Text>
                </View>
              }
            >
              <View class="gap-2">
                <Each of={timed()} key={(line, index) => `${line.time}:${index}`}>
                  {(line, index) => (
                    <Pressable
                      label={line().text || "♪"}
                      selected={index() === active()}
                      disabled={!props.onSeek}
                      onPress={() => props.onSeek?.(line().time)}
                      class="w-full cursor-pointer items-start rounded-sm"
                    >
                      <Text class={`text-base ${index() === active() ? "font-semibold text-accent-text" : "text-fg-subtle"}`}>{line().text || "♪"}</Text>
                    </Pressable>
                  )}
                </Each>
              </View>
            </If>
          }
        >
          <View class="gap-3">
            <Text class="text-xs text-fg-muted">{t("music.lyrics.hint")}</Text>
            <TextArea
              label={t("music.lyrics.title")}
              rows={8}
              maxLength={65536}
              disabled={feedback.pending()}
              value={content()}
              onCommit={(value) => draft.set({ id: props.trackId ?? "", content: value })}
            />
            <View class="flex-row">
              <Button size="sm" label={t("music.actions.save")} pending={feedback.pending()} onPress={save} />
            </View>
          </View>
        </If>
      </If>
      <FeedbackLine feedback={feedback} />
    </View>
  );
}

/** The track page's lyrics: editable. */
export function LyricsEditor(props: { trackId: string }) {
  return <MusicLyrics trackId={props.trackId} editable />;
}
