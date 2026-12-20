// web/'s MusicAgentResult: a selection the Agent made, read from its ref in
// its thread (outside the model's context). Tracks can be left out and
// reordered, auditioned, refined in a follow-up, or saved as a playlist (the
// Agent asks to confirm). Editing only affects the next attached selection.
import { Scroll, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, Field, Icon, IconButton, Pressable } from "lumilio-ui";
import { Checkbox } from "lumilio-ui/controls";
import { tn } from "../../lib/i18n";
import { api } from "../../lib/session";
import { formatMusicDuration, trackArtist, trackId, trackTitle, type MusicTrack } from "./model";
import { playTracks } from "./player";

export function MusicSelection(props: {
  refId: string;
  threadId: string;
  title?: string;
  disabled?: boolean;
  /** A follow-up with the selected tracks attached (refine, save). */
  onSend?: (prompt: string, ids: string[]) => void;
}) {
  const tracks = signal<MusicTrack[] | null>(null);
  const truncated = signal(false);
  const failed = signal(false);
  const order = signal<string[] | null>(null);
  const excluded = signal<string[]>([]);
  const refine = signal("");
  const playlistTitle = signal("");
  void api.GET("/api/v1/agent/refs/{id}/music", { params: { path: { id: props.refId }, query: { thread_id: props.threadId } } } as never).then(
    ({ data }) => {
      if (!data) return failed.set(true);
      const body = data as { tracks?: MusicTrack[]; truncated?: boolean };
      truncated.set(Boolean(body.truncated));
      tracks.set((body.tracks ?? []) as MusicTrack[]);
    },
    () => failed.set(true),
  );
  const ordered = () => {
    const byId = new Map((tracks() ?? []).map((track) => [trackId(track), track]));
    return (order() ?? (tracks() ?? []).map(trackId)).flatMap((id) => (byId.has(id) ? [byId.get(id)!] : []));
  };
  const selected = () => ordered().filter((track) => !excluded().includes(trackId(track)));
  const ids = () => selected().map(trackId);
  const move = (index: number, delta: number) => {
    const next = ordered().map(trackId);
    const target = index + delta;
    if (target < 0 || target >= next.length) return;
    [next[index], next[target]] = [next[target]!, next[index]!];
    order.set(next);
  };
  const submitRefine = () => {
    if (props.onSend && !props.disabled && ids().length > 0 && refine().trim()) props.onSend(refine().trim(), ids());
  };
  const submitSave = () => {
    if (props.onSend && !props.disabled && ids().length > 0 && playlistTitle().trim()) props.onSend(t("music.agent.savePrompt", { title: playlistTitle().trim() }), ids());
  };
  return (
    <View role="region" accessibilityLabel={t("music.agent.selection")} class="gap-3 rounded-lg border border-border bg-bg p-3">
      {failed() ? (
        <Text role="alert" class="text-sm text-fg-muted">
          {t("music.agent.unavailable")}
        </Text>
      ) : tracks() === null ? (
        <Text role="status" class="text-sm text-fg-muted">
          {t("music.agent.loading")}
        </Text>
      ) : (
        <View class="gap-3">
          <View class="flex-row items-center gap-3">
            <Text role="header" accessibilityLevel={3} class="min-w-0 flex-1 truncate text-sm font-medium text-fg">
              {props.title || t("music.agent.selection")}
            </Text>
            <Button size="sm" leadingIcon="lucide/play" label={t("music.agent.audition")} disabled={selected().length === 0} onPress={() => playTracks(selected())} />
          </View>
          <If when={truncated()}>
            <Text class="text-xs text-fg-muted">{t("music.agent.bounded")}</Text>
          </If>
          <View class="overflow-hidden rounded-md border border-border">
            <Scroll style={{ maxHeight: 320 }}>
              <View web={{ element: "ol" }}>
                {ordered().map((track, index) => (
                  <View web={{ element: "li" }} class={`flex-row items-center gap-2 px-2 py-1.5 hover:bg-hover ${index > 0 ? "border-t border-border" : ""}`}>
                    <If when={Boolean(props.onSend)}>
                      <Checkbox
                        label={t("music.agent.selectTrack", { title: trackTitle(track) })}
                        disabled={props.disabled}
                        checked={!excluded().includes(trackId(track))}
                        onChange={(checked) => excluded.set(checked ? excluded().filter((id) => id !== trackId(track)) : [...excluded(), trackId(track)])}
                      />
                    </If>
                    <Pressable label={trackTitle(track)} class="min-w-0 flex-1" onPress={() => playTracks(ordered(), index)}>
                      <Text class="truncate text-sm font-medium text-fg">{trackTitle(track)}</Text>
                      <Text class="truncate text-xs text-fg-muted">{trackArtist(track)}</Text>
                    </Pressable>
                    <Text class="shrink-0 tabular-nums text-xs text-fg-muted">{formatMusicDuration(track.duration)}</Text>
                    <If when={Boolean(props.onSend)}>
                      <IconButton
                        size="sm"
                        label={t("music.agent.moveUp", { title: trackTitle(track) })}
                        icon={<Icon name="lucide/arrow-up" />}
                        disabled={props.disabled || index === 0}
                        onPress={() => move(index, -1)}
                      />
                      <IconButton
                        size="sm"
                        label={t("music.agent.moveDown", { title: trackTitle(track) })}
                        icon={<Icon name="lucide/arrow-down" />}
                        disabled={props.disabled || index === ordered().length - 1}
                        onPress={() => move(index, 1)}
                      />
                    </If>
                  </View>
                ))}
              </View>
            </Scroll>
          </View>
          <If when={Boolean(props.onSend)}>
            <View class="gap-2 border-t border-border pt-3">
              <Text class="text-xs text-fg-muted">{tn("music.agent.selected", ids().length)}</Text>
              <View class="flex-row items-center gap-2">
                <View class="min-w-0 flex-1">
                  <Field
                    size="sm"
                    hideLabel
                    label={t("music.agent.refine")}
                    placeholder={t("music.agent.refine")}
                    value={refine()}
                    disabled={props.disabled}
                    onChange={(value) => refine.set(value)}
                    onSubmit={submitRefine}
                  />
                </View>
                <Button size="sm" label={t("music.agent.refine")} disabled={props.disabled || ids().length === 0 || !refine().trim()} onPress={submitRefine} />
              </View>
              <View class="flex-row items-center gap-2">
                <View class="min-w-0 flex-1">
                  <Field
                    size="sm"
                    hideLabel
                    label={t("music.agent.playlistTitle")}
                    placeholder={t("music.agent.playlistTitle")}
                    maxLength={100}
                    value={playlistTitle()}
                    disabled={props.disabled}
                    onChange={(value) => playlistTitle.set(value)}
                    onSubmit={submitSave}
                  />
                </View>
                <Button size="sm" variant="primary" label={t("music.agent.save")} disabled={props.disabled || ids().length === 0 || !playlistTitle().trim()} onPress={submitSave} />
              </View>
            </View>
          </If>
        </View>
      )}
    </View>
  );
}
