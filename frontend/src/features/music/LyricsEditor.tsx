// web/'s MusicLyrics, editable (the track page): plain text or LRC lyrics,
// saved at the lyrics' revision. Following timed lines during playback
// (lyrics.ts, parseTimedLyrics) belongs to the now-playing view, not here.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Heading, TextArea } from "lumilio-ui";
import { localizeAPIProblem } from "../../lib/problem";
import { api } from "../../lib/session";
import { toast } from "../../lib/toast";

export function LyricsEditor(props: { trackId: string }) {
  const content = signal<string | null>(null);
  const revision = signal(0);
  const draft = signal<string | null>(null);
  const failure = signal("");
  const loadFailed = signal(false);
  const busy = signal(false);
  const load = () =>
    void api.GET("/api/v1/music/tracks/{id}/lyrics", { params: { path: { id: props.trackId } } } as never).then(
      ({ data, response }) => {
        // No lyrics yet is an empty text at revision 0.
        const body = data as { content?: string; revision?: number } | undefined;
        if (!body && response.status !== 404) return loadFailed.set(true);
        content.set(body?.content ?? "");
        revision.set(body?.revision ?? 0);
        loadFailed.set(false);
      },
      () => loadFailed.set(true),
    );
  load();
  async function save() {
    busy.set(true);
    failure.set("");
    try {
      const { error, response } = await api.PUT("/api/v1/music/tracks/{id}/lyrics", { params: { path: { id: props.trackId } }, body: { content: draft() ?? content() ?? "", revision: revision() } } as never);
      if (!response.ok) throw error;
      draft.set(null);
      toast(t("settings.section.saved"), { tone: "success" });
      load();
    } catch (error) {
      failure.set(localizeAPIProblem(error, t("music.lyrics.loadError")));
    } finally {
      busy.set(false);
    }
  }
  return (
    <View role="group" accessibilityLabel={t("music.lyrics.title")} class="w-96 gap-2">
      <Heading level={2}>{t("music.lyrics.title")}</Heading>
      {loadFailed() ? (
        <View class="flex-row items-center gap-3">
          <Text role="alert" class="text-sm text-danger">{t("music.lyrics.loadError")}</Text>
          <Button size="sm" label={t("common.retry")} onPress={load} />
        </View>
      ) : content() === null ? (
        <Text class="text-sm text-fg-muted">{t("common.loading")}</Text>
      ) : (
        <View class="gap-2">
          <Text class="text-xs text-fg-muted">{t("music.lyrics.hint")}</Text>
          {failure() ? <Alert tone="danger">{failure()}</Alert> : null}
          <TextArea label={t("music.lyrics.title")} rows={8} maxLength={65536} disabled={busy()} value={draft() ?? content()!} onCommit={draft.set} />
          <View class="flex-row">
            <Button size="sm" label={t("music.actions.save")} disabled={busy()} onPress={() => void save()} />
          </View>
        </View>
      )}
    </View>
  );
}
