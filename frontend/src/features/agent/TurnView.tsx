// One turn of the conversation in the Agent panel (web/'s ChatMessages and
// ConfirmBlock on lumilio-ui/agent): the question with the exact scope it was
// sent with, the run's tool steps as AgentSteps, the answer as Markdown as it
// streams (its links open a page of the app or, outside it, a web page),
// results, a paused action as an ApprovalCard (Confirm / Cancel, then its
// receipt in a polite live region), and a stop. A failure is the panel's
// (web/'s connection error, above the conversation).
import { computed, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Badge, Spinner, TextLink } from "lumilio-ui";
import { AgentMarkdown, AgentSteps, ApprovalCard } from "lumilio-ui/agent";
import { ChatWidget } from "./widgets/WidgetCard";
import { MusicSelection } from "../music";
import { agentNavigate, currentThreadId, generating, openReplyLink, resume, sendSelection, type Turn } from "./store";
import type { PickedMode } from "./composer";
import { approvalReceipt, approvalState, confirmationMessage, panelStep, traceCopy } from "./trace";

export function TurnView(props: { turn: Turn; showQuery?: boolean }) {
  const copy = computed(traceCopy);
  const steps = computed(() => props.turn.tools.map((tool) => panelStep(tool, copy())));
  const info = () => props.turn.confirm?.interrupt.info ?? {};
  const action = () => info().action ?? info().Action;
  const state = computed(() => approvalState(props.turn));
  const receipt = () => approvalReceipt(props.turn);
  const playlistId = () => props.turn.receipts.find((candidate) => candidate.status === "committed" && candidate.playlist_id)?.playlist_id;
  /** web/'s ConfirmBlock outcome: the receipt once the Server has answered, or what it is doing. */
  const outcome = () => {
    switch (state()) {
      case "committed":
        return receipt()?.message ?? t("lumilio.chat.confirmation.committed");
      case "rejected":
        return receipt()?.message ?? t("lumilio.chat.confirmation.rejected");
      case "cancelled":
        return t("lumilio.messages.stopped");
      case "submitting_approval":
        return t("lumilio.chat.confirmation.applying");
      case "submitting_rejection":
        return t("lumilio.chat.confirmation.rejecting");
      default:
        return undefined;
    }
  };
  const waiting = () => state() === "pending" || state() === "failed";
  // Receipts the paused action's card does not already show.
  const otherReceipts = () => props.turn.receipts.filter((candidate) => candidate !== receipt() || !props.turn.confirm);
  return (
    <View class="gap-2">
      <If when={props.showQuery}>
        <View class="items-end gap-1">
          <View class="rounded-lg bg-bg-sunken px-3 py-2" style={{ maxWidth: "80%" }}>
            <Text class="text-sm text-fg">
              {props.turn.query}
            </Text>
          </View>
          <If when={props.turn.mode !== "free" || props.turn.mentions.length > 0 || Boolean(props.turn.context?.length)}>
            {/* web/'s turn scope: exactly what this turn was sent with. */}
            <View role="group" accessibilityLabel={t("lumilio.turnScope.label")} class="flex-row flex-wrap justify-end gap-1" style={{ maxWidth: "80%" }}>
              <If when={props.turn.mode !== "free"}>
                <Badge>{t(`lumilio.quickActions.${props.turn.mode as PickedMode}.label`)}</Badge>
              </If>
              <Each of={props.turn.context ?? []} key={(item) => item.type}>
                {(item) => <Badge>{item().label}</Badge>}
              </Each>
              <Each of={props.turn.mentions} key={(mention) => `${mention.type}:${mention.id}`}>
                {(mention) => <Badge tone={props.turn.dropped.includes(`${mention().type}:${mention().id}`) ? "warning" : "neutral"}>{mention().label}</Badge>}
              </Each>
            </View>
          </If>
          <Each of={props.turn.mentions.filter((mention) => props.turn.dropped.includes(`${mention.type}:${mention.id}`))} key={(mention) => `${mention.type}:${mention.id}`}>
            {(mention) => <Text class="text-xs text-warning">{t("lumilio.turnScope.mentionDropped", { label: mention().label })}</Text>}
          </Each>
        </View>
      </If>
      <If when={steps().length > 0}>
        <AgentSteps steps={steps()} />
      </If>
      <If when={Boolean(props.turn.text)}>
        {/* web/'s ChatMessages: the answer is Markdown, formatted as it streams. */}
        <AgentMarkdown markdown={props.turn.text} streaming={props.turn.status === "running"} onLinkPress={openReplyLink} />
      </If>
      <If when={props.turn.status === "running" && !props.turn.text && steps().length === 0}>
        <View class="flex-row items-center gap-2">
          <Spinner size={16} label={t("lumilio.dock.busy")} />
          <Text class="text-sm text-fg-muted">{t("lumilio.messages.thinking")}</Text>
        </View>
      </If>
      <If when={currentThreadId()}>
        {(thread) => (
          <Each of={props.turn.widgets} key={(widget) => widget.refId}>
            {(widget) => (
              <If
                when={widget().widget === "music_tracks"}
                else={<ChatWidget refId={widget().refId} threadId={thread()} widget={widget().widget} title={widget().title} />}
              >
                <MusicSelection refId={widget().refId} threadId={thread()} title={widget().title} disabled={generating() || props.turn.status === "awaiting"} onSend={sendSelection(widget().title)} />
              </If>
            )}
          </Each>
        )}
      </If>
      <If when={state()}>
        {(current) => (
          <ApprovalCard
            heading={t("lumilio.chat.confirmation.title")}
            message={confirmationMessage(info()) || undefined}
            state={current()}
            outcome={outcome()}
            error={t("lumilio.chat.confirmation.failed")}
            confirmLabel={current() === "failed" ? t("lumilio.chat.confirmation.retry") : t("lumilio.chat.confirmation.confirm")}
            cancelLabel={t("common.cancel")}
            onConfirm={() => void resume(true)}
            onCancel={() => void resume(false)}
          >
            <If when={action() === "save_music_playlist"}>
              <View class="gap-2">
                <If when={Boolean(info().skip_existing)}>
                  <Text class="text-xs text-fg-muted">{t("music.agent.skipExisting")}</Text>
                </If>
                <If when={Boolean(info().ref_id && currentThreadId() && waiting())}>
                  <MusicSelection refId={String(info().ref_id)} threadId={currentThreadId()!} />
                </If>
                <If when={current() === "committed" && playlistId()}>
                  {(id) => (
                    <TextLink label={t("music.agent.openPlaylist")} class="self-start" onPress={() => agentNavigate(`/music/playlists/${id()}`)} />
                  )}
                </If>
              </View>
            </If>
          </ApprovalCard>
        )}
      </If>
      <Each of={otherReceipts()} key={(candidate) => candidate.effect_id}>
        {(candidate) => (
          <View accessibilityLiveRegion="polite" class="rounded-md border border-border px-3 py-2">
            <Text class="text-sm text-fg">{candidate().message}</Text>
          </View>
        )}
      </Each>
      <If when={!props.turn.confirm && playlistId()}>
        {(id) => (
          <TextLink label={t("music.agent.openPlaylist")} class="self-start" onPress={() => agentNavigate(`/music/playlists/${id()}`)} />
        )}
      </If>
      <If when={props.turn.status === "stopped"}>
        <Text class="text-xs text-fg-subtle">{t("lumilio.messages.stopped")}</Text>
      </If>
    </View>
  );
}
