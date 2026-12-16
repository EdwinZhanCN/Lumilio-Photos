// One turn of the conversation, as both the island's trace and the panel show
// it: the question, the answer as it streams, a paused action's confirmation,
// the receipts of confirmed actions (a polite live region), and a failure or a
// stop.
import { Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button } from "lumilio-ui";
import { tn } from "../../lib/i18n";
import { ChatWidget } from "./widgets/WidgetCard";
import { MusicSelection } from "../music";
import { agentNavigate, currentThreadId, generating, resume, send, type Turn } from "./store";

/** web/'s confirmationCopy: the question a paused action asks, naming its object and count. */
function confirmationMessage(info: Record<string, unknown>): string {
  const action = info.action ?? info.Action;
  const count = info.count ?? info.Count;
  const title = (info.title ?? info.Title) as string | undefined;
  if (action === "save_music_playlist" && title && typeof count === "number")
    return info.playlist_id ? tn("music.agent.confirmAppend", count, { title }) : tn("music.agent.confirmCreate", count, { title });
  if (action === "create_album" && title && typeof count === "number") return tn("lumilio.chat.confirmation.createAlbum", count, { title });
  if (action === "add_to_album" && typeof count === "number") return tn("lumilio.chat.confirmation.addToAlbum", count);
  return String(info.message ?? info.Message ?? "");
}

export function TurnView(props: { turn: Turn; showQuery?: boolean }) {
  const info = () => props.turn.confirm?.interrupt.info ?? {};
  const message = () => confirmationMessage(info());
  const playlistId = () => props.turn.receipts.find((receipt) => receipt.status === "committed" && receipt.playlist_id)?.playlist_id;
  // A selection's follow-up: refine or save, with the selected tracks attached (web/'s WidgetBlockView).
  const sendSelection = (title: string | undefined) => (prompt: string, ids: string[]) =>
    void send(prompt, { mode: "curate", context: [{ type: "selection", label: title || t("music.title"), asset_ids: ids }] });
  return (
    <View class="gap-2">
      {props.showQuery ? (
        <View class="self-end gap-1">
          <View class="rounded-lg bg-accent-soft px-3 py-1.5">
            <Text class="text-sm text-fg">{props.turn.query}</Text>
          </View>
          {props.turn.mode !== "free" || props.turn.mentions.length > 0 ? (
            // web/'s turn scope: exactly what this turn was sent with.
            <View role="group" accessibilityLabel={t("lumilio.turnScope.label")} class="flex-row flex-wrap justify-end gap-1">
              {props.turn.mode !== "free" ? <Text class="rounded-sm bg-bg-sunken px-1.5 text-xs text-fg-muted">{t(`lumilio.quickActions.${props.turn.mode}.label`)}</Text> : null}
              {props.turn.mentions.map((mention) => (
                <Text class="rounded-sm bg-bg-sunken px-1.5 text-xs text-fg-muted">{mention.label}</Text>
              ))}
            </View>
          ) : null}
          {props.turn.mentions
            .filter((mention) => props.turn.dropped.includes(`${mention.type}:${mention.id}`))
            .map((mention) => (
              <Text class="text-xs text-warning">{t("lumilio.turnScope.mentionDropped", { label: mention.label })}</Text>
            ))}
        </View>
      ) : null}
      {props.turn.text ? <Text class="text-sm text-fg">{props.turn.text}</Text> : null}
      {props.turn.status === "running" && !props.turn.text ? <Text class="text-sm text-fg-muted">{t("lumilio.messages.thinking")}</Text> : null}
      {props.turn.widgets
        .filter((widget) => widget.widget === "music_tracks" && currentThreadId())
        .map((widget) => (
          <MusicSelection refId={widget.refId} threadId={currentThreadId()!} title={widget.title} disabled={generating()} onSend={sendSelection(widget.title)} />
        ))}
      {/* Asset results: web/'s widget cards, each with Pin. */}
      {props.turn.widgets
        .filter((widget) => widget.widget !== "music_tracks" && currentThreadId())
        .map((widget) => (
          <ChatWidget refId={widget.refId} threadId={currentThreadId()!} widget={widget.widget} title={widget.title} />
        ))}
      {props.turn.confirm && props.turn.confirm.state !== "done" ? (
        <View class="gap-2 rounded-lg border border-border bg-bg-sunken p-3">
          <Text class="text-sm font-medium text-fg">{t("lumilio.chat.confirmation.title")}</Text>
          {message() ? <Text class="text-sm text-fg-muted">{message()}</Text> : null}
          {(info().action ?? info().Action) === "save_music_playlist" && info().ref_id && currentThreadId() && props.turn.confirm.state === "pending" ? (
            <MusicSelection refId={String(info().ref_id)} threadId={currentThreadId()!} />
          ) : null}
          {props.turn.confirm.state === "pending" ? (
            <View class="flex-row gap-2">
              <Button size="sm" variant="primary" label={t("lumilio.chat.confirmation.confirm")} onPress={() => void resume(true)} />
              <Button size="sm" variant="ghost" label={t("common.cancel")} onPress={() => void resume(false)} />
            </View>
          ) : (
            <Text class="text-xs text-fg-muted">{props.turn.confirm.approved ? t("lumilio.chat.confirmation.applying") : t("lumilio.chat.confirmation.rejecting")}</Text>
          )}
        </View>
      ) : null}
      {props.turn.receipts.map((receipt) => (
        <View accessibilityLiveRegion="polite" class="rounded-md border border-border px-3 py-2">
          <Text class="text-sm text-fg">{receipt.message}</Text>
        </View>
      ))}
      {playlistId() ? (
        <View role="link" accessibilityLabel={t("music.agent.openPlaylist")} onPress={() => agentNavigate(`/music/playlists/${playlistId()}`)} class="self-start">
          <Text class="text-sm text-accent-text">{t("music.agent.openPlaylist")}</Text>
        </View>
      ) : null}
      {props.turn.error ? <Alert tone="danger">{props.turn.error}</Alert> : null}
      {props.turn.status === "stopped" ? <Text class="text-xs text-fg-muted">{t("lumilio.messages.stopped")}</Text> : null}
    </View>
  );
}
