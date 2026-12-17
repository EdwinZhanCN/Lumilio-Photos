// web/'s MusicAgentResult: a selection the Agent made, read from its ref in
// its thread (outside the model's context). Tracks can be left out and
// reordered, auditioned, refined in a follow-up, or saved as a playlist (the
// Agent asks to confirm). Editing only affects the next attached selection.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, Field, Icon, IconButton, Spinner } from "lumilio-ui";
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
  const failed = signal(false);
  const order = signal<string[] | null>(null);
  const excluded = signal<string[]>([]);
  const refine = signal("");
  const playlistTitle = signal("");
  void api
    .GET("/api/v1/agent/refs/{id}/music", { params: { path: { id: props.refId }, query: { thread_id: props.threadId } } } as never)
    .then(({ data }) => (data ? tracks.set(((data as { tracks?: MusicTrack[] }).tracks ?? []) as MusicTrack[]) : failed.set(true)), () => failed.set(true));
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
  return (
    <View role="region" accessibilityLabel={t("music.agent.selection")} class="gap-2 rounded-lg border border-border p-3">
      {failed() ? (
        <Text class="text-sm text-fg-muted">{t("music.agent.unavailable")}</Text>
      ) : tracks() === null ? (
        <Spinner label={t("music.agent.loading")} />
      ) : (
        <View class="gap-2">
          <View class="flex-row items-center gap-2">
            <Text class="flex-1 text-sm font-medium text-fg">{props.title || t("music.agent.selection")}</Text>
            <Button size="sm" leadingIcon="lucide/play" label={t("music.agent.audition")} disabled={selected().length === 0} onPress={() => playTracks(selected())} />
          </View>
          <Text class="text-xs text-fg-muted">{t("music.agent.bounded")}</Text>
          <View web={{ element: "ul" }} class="gap-1">
            {ordered().map((track, index) => (
              <View web={{ element: "li" }} class="flex-row items-center gap-2">
                <Checkbox
                  label={t("music.agent.selectTrack", { title: trackTitle(track) })}
                  checked={!excluded().includes(trackId(track))}
                  onChange={(checked) => excluded.set(checked ? excluded().filter((id) => id !== trackId(track)) : [...excluded(), trackId(track)])}
                />
                <View class="min-w-0 flex-1">
                  <Text class="truncate text-sm text-fg">{trackTitle(track)}</Text>
                  <Text class="truncate text-xs text-fg-muted">{trackArtist(track)}</Text>
                </View>
                <Text class="tabular-nums text-xs text-fg-muted">{formatMusicDuration(track.duration)}</Text>
                <IconButton size="sm" label={t("music.agent.moveUp", { title: trackTitle(track) })} icon={<Icon name="lucide/arrow-up" />} disabled={index === 0} onPress={() => move(index, -1)} />
                <IconButton size="sm" label={t("music.agent.moveDown", { title: trackTitle(track) })} icon={<Icon name="lucide/arrow-down" />} disabled={index === ordered().length - 1} onPress={() => move(index, 1)} />
              </View>
            ))}
          </View>
          {props.onSend ? (
            <View class="gap-2 border-t border-border pt-3">
              <Text class="text-xs text-fg-muted">{tn("music.agent.selected", ids().length)}</Text>
              <View class="flex-row items-end gap-2">
                <View class="flex-1">
                  <Field label={t("music.agent.refine")} placeholder={t("music.agent.refine")} value={refine()} disabled={props.disabled} onChange={(value) => refine.set(value)} />
                </View>
                <Button
                  size="sm"
                  label={t("music.agent.refine")}
                  disabled={props.disabled || ids().length === 0 || !refine().trim()}
                  onPress={() => props.onSend!(refine().trim(), ids())}
                />
              </View>
              <View class="flex-row items-end gap-2">
                <View class="flex-1">
                  <Field label={t("music.agent.playlistTitle")} placeholder={t("music.agent.playlistTitle")} maxLength={100} value={playlistTitle()} disabled={props.disabled} onChange={(value) => playlistTitle.set(value)} />
                </View>
                <Button
                  size="sm"
                  variant="primary"
                  label={t("music.agent.save")}
                  disabled={props.disabled || ids().length === 0 || !playlistTitle().trim()}
                  onPress={() => props.onSend!(t("music.agent.savePrompt", { title: playlistTitle().trim() }), ids())}
                />
              </View>
            </View>
          ) : null}
        </View>
      )}
    </View>
  );
}
