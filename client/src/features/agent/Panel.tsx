// Both hosts share the conversation and size. The active NavPage owns the panel.
import { cleanup, computed, Scroll, signal, Text, untracked, View, windowSize } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, headingFace, Icon, IconButton, isLumi, partClass, Pressable, Spinner, TextLink } from "lumilio-ui";
import { ResizablePanel, ResizablePanelGroup } from "lumilio-ui/layout";
import { Sheet, Tooltip } from "lumilio-ui/overlays";
import { AgentComposer, Lumi, lumiPose, type AgentComposerState, type IslandMention, type LumiState } from "lumilio-ui/agent";
import { activeContext, exclude } from "../../lib/agent/contextStore";
import { readPreference, writePreference } from "../../platform/storage";
import { user } from "../auth";
import { turnSucceeded } from "./trace";
import { TurnView } from "./TurnView";
import { availability, isPickedMode, loadMentionCandidates, mentionCandidates, mentionsFailed, modeOptions, refreshAgentAvailability, toMention, type AgentAvailability } from "./composer";
import { agentNavigate, canRetry, closePanel, generating, lastTurn, maximised, panelOpen, reset, retry, send, stop, stopping, turns, usage, viewerHostsPanel } from "./store";

const preference = "lumilio.agent.panel";
const MIN_WIDTH = 320;
const MAX_WIDTH = 640;
const DEFAULT_WIDTH = 400;
/** web/'s useCapabilities(5000) while the panel is open. */
const AVAILABILITY_POLL_MS = 5000;
const width = signal(DEFAULT_WIDTH);
const clampWidth = (value: number) => (Number.isFinite(value) ? Math.max(MIN_WIDTH, Math.min(MAX_WIDTH, Math.round(value))) : DEFAULT_WIDTH);
let changed = false;

/** Why the person cannot use the Agent now, as web/'s one sentence; null when they can. */
const reasons: Partial<Record<AgentAvailability, () => string>> = {
  checking: () => t("lumilio.agent.checking"),
  disabled: () => t("lumilio.agent.disabled"),
  not_configured: () => t("lumilio.agent.notConfigured"),
  unreachable: () => t("lumilio.agent.unreachable"),
};
const unavailableReason = () => reasons[availability()]?.() ?? null;

/** web/'s AgentUIAvailability: the Server's word, then the run's. */
type PanelState = AgentAvailability | "busy" | "degraded";
const panelState = computed<PanelState>(() => (availability() !== "ready" ? availability() : generating() ? "busy" : lastTurn()?.error ? "degraded" : "ready"));
const stateWords: Record<PanelState, () => string> = {
  checking: () => t("lumilio.dock.checking"),
  disabled: () => t("lumilio.dock.disabled"),
  not_configured: () => t("lumilio.dock.notConfigured"),
  ready: () => t("lumilio.dock.ready"),
  busy: () => t("lumilio.dock.busy"),
  degraded: () => t("lumilio.dock.degraded"),
  unreachable: () => t("lumilio.dock.unreachable"),
};

export function AgentPanel(props: { inViewer?: boolean }) {
  return (
    <If when={panelOpen() && (props.inViewer || !viewerHostsPanel())}>
      <PanelContent />
    </If>
  );
}

/** Lumi in the header, posed by what the Agent is doing. */
function AgentMascot() {
  const pose = lumiPose(
    computed<LumiState>(() => {
      if (unavailableReason() !== null) return availability() === "checking" ? "ready" : "unavailable";
      if (generating()) return "working";
      if (lastTurn()?.status === "awaiting") return "waiting";
      return turnSucceeded(lastTurn()) ? "succeeded" : "ready";
    }),
    "ready",
  );
  return <Lumi pose={pose()} />;
}

/**
 * The reason as web/'s one sentence, with "Open AI settings" for an
 * administrator once the Server answered. On a wide window the panel stays
 * open beside Settings; the full-screen one closes.
 */
function Reason(props: { muted?: boolean; narrow: boolean }) {
  return (
    <View class="min-w-0 flex-1 flex-row flex-wrap items-center gap-1">
      <Text class={`text-sm ${props.muted ? "text-fg-muted" : "text-fg"}`}>{unavailableReason() ?? ""}</Text>
      <If when={user()?.role === "admin" && availability() !== "unreachable"}>
        <TextLink
          label={t("lumilio.chat.openAiSettings")}
          onPress={() => {
            if (props.narrow) closePanel();
            agentNavigate("/settings/ai");
          }}
        />
      </If>
    </View>
  );
}

function Status() {
  const format = (count: number) => (count < 1000 ? String(count) : String(Number((count / 1000).toFixed(1))) + "k");
  // Light Table's tone: danger when unreachable, warning when degraded, else
  // subtle. On Lumi's ground the words are its ink and say the state alone.
  const label = () => (
    <Text class={`truncate text-xs ${isLumi() ? partClass.lumi.ink : panelState() === "unreachable" ? "text-danger" : panelState() === "degraded" ? "text-warning" : "text-fg-subtle"}`}>
      {stateWords[panelState()]()}
    </Text>
  );
  return (
    <If when={usage()} else={label()}>
      {(tokens) => <Tooltip text={t("lumilio.dock.usageHint", { prompt: format(tokens().promptTokens), completion: format(tokens().completionTokens) })}>{label()}</Tooltip>}
    </If>
  );
}

function PanelContent() {
  const mode = signal<string | null>(null);
  const mentions = signal<IslandMention[]>([]);
  const narrow = computed(() => windowSize().width < 1024);
  const full = computed(() => narrow() || maximised());
  const state = computed<AgentComposerState>(() => (generating() ? "running" : lastTurn()?.status === "awaiting" ? "approval" : "idle"));
  // web/ shows only the sentence while nothing was said yet; with a
  // conversation it keeps the turns and disables the composer.
  const showNotice = computed(() => unavailableReason() !== null && turns().length === 0);
  if (!changed)
    void readPreference(preference, DEFAULT_WIDTH).then(
      (value) => {
        if (!changed) width.set(clampWidth(value));
      },
      () => undefined,
    );
  // Read the capability now and every 5 s while open (an administrator may
  // have just turned the Agent on in Settings).
  let polling = true;
  let timer: ReturnType<typeof setTimeout> | undefined;
  const poll = () =>
    void refreshAgentAvailability().then(() => {
      if (polling) timer = setTimeout(poll, AVAILABILITY_POLL_MS);
    });
  untracked(poll);
  cleanup(() => {
    polling = false;
    if (timer !== undefined) clearTimeout(timer);
  });

  const headerButton = () => (isLumi() ? "onLumi" : "ghost");
  const content = () => (
    <View web={{ element: "aside" }} accessibilityLabel={t("lumilio.dock.title")} class="min-h-0 flex-1 bg-bg text-fg">
      <View class={`h-12 shrink-0 flex-row items-center gap-2 pl-4 pr-2 ${isLumi() ? partClass.lumi.ground : "border-b border-border"}`}>
        <AgentMascot />
        <View class="min-w-0 flex-1">
          <Text role="header" accessibilityLevel={2} class={`truncate text-sm ${isLumi() ? `${headingFace()} ${partClass.lumi.ink}` : "font-medium text-fg"}`}>
            {t("lumilio.dock.title")}
          </Text>
          <Status />
        </View>
        <If when={turns().length > 0}>
          <IconButton variant={headerButton()} label={t("lumilio.chat.newConversation")} icon={<Icon name="lucide/rotate-ccw" />} onPress={reset} />
        </If>
        <If when={!narrow()}>
          <IconButton
            variant={headerButton()}
            label={maximised() ? t("lumilio.panel.restore") : t("lumilio.panel.maximise")}
            icon={<Icon name={maximised() ? "lucide/minimize-2" : "lucide/maximize-2"} />}
            onPress={() => maximised.set(!maximised())}
          />
        </If>
        <IconButton variant={headerButton()} label={t("lumilio.dock.close")} icon={<Icon name="lucide/x" />} onPress={closePanel} />
      </View>
      <If when={showNotice()}>
        <View class="flex-row items-center gap-2 p-4">
          <If when={availability() === "checking"}>
            <Spinner size={16} label={t("lumilio.dock.checking")} />
          </If>
          <Reason muted narrow={narrow()} />
        </View>
      </If>
      <If when={!showNotice()}>
        <Scroll class="min-h-0 flex-1">
          <View class="gap-4 p-4">
            <If when={unavailableReason()}>
              <Alert tone="warning">
                <Reason narrow={narrow()} />
              </Alert>
            </If>
            {/* web/'s connection error: the last turn's, above the conversation. */}
            <If when={lastTurn()?.error}>
              {(error) => (
                <Alert
                  tone="danger"
                  action={
                    unavailableReason() === null && lastTurn() && canRetry(lastTurn()!) ? (
                      <Button size="sm" leadingIcon="lucide/rotate-ccw" label={t("lumilio.chat.retry")} onPress={() => retry(lastTurn()!)} />
                    ) : undefined
                  }
                >
                  {error()}
                </Alert>
              )}
            </If>
            <If when={turns().length === 0}>
              <Text class="text-sm text-fg-muted">{t("lumilio.chat.empty")}</Text>
              <View class="overflow-hidden rounded-lg border border-border">
                <Each of={modeOptions()} key={(item) => item.id}>
                  {(item, index) => (
                    <Pressable
                      label={item().label}
                      pressed={mode() === item().id}
                      class={`gap-0.5 px-3 py-2 active:bg-active ${index() ? "border-t border-border" : ""} ${mode() === item().id ? "bg-accent-soft" : "hover:bg-hover"}`}
                      onPress={() => mode.set(mode() === item().id ? null : item().id)}
                    >
                      <Text class={`text-sm font-medium ${mode() === item().id ? "text-accent-text" : "text-fg"}`}>{item().label}</Text>
                      <Text class="text-xs text-fg-muted">{item().description}</Text>
                    </Pressable>
                  )}
                </Each>
              </View>
              <Text class="text-xs text-fg-subtle">{t("lumilio.chat.sessionDisclosure")}</Text>
            </If>
            <Each of={turns()} key={(turn) => turn.id}>
              {(turn) => <TurnView turn={turn()} showQuery />}
            </Each>
          </View>
        </Scroll>
        <View class="shrink-0 border-t border-border p-3">
          <View class="w-full self-center" style={{ maxWidth: 768 }}>
            {/* A new conversation keeps the draft, mode and mentions, as web/'s does. */}
            <AgentComposer
              modes={modeOptions()}
              mode={mode()}
              onModeChange={mode.set}
              mentionOptions={mentionCandidates()}
              mentions={mentions()}
              onMentionsChange={mentions.set}
              onOpenMentions={loadMentionCandidates}
              context={activeContext()}
              onRemoveContext={exclude}
              state={state()}
              stopping={stopping()}
              disabled={unavailableReason() !== null}
              placeholder={unavailableReason() ?? undefined}
              notice={mentionsFailed() && unavailableReason() === null ? <Alert tone="warning">{t("lumilio.mention.partialFailure")}</Alert> : undefined}
              onSubmit={(text) => {
                const picked = mode();
                const scope = { mode: isPickedMode(picked) ? picked : undefined, mentions: mentions().map(toMention) };
                mode.set(null);
                mentions.set([]);
                void send(text, scope);
              }}
              onStop={() => void stop()}
            />
          </View>
        </View>
      </If>
    </View>
  );

  // Keep the wall interactive outside the panel. The flexible spacer
  // absorbs changes in window width without changing the saved size.
  return (
    <If
      when={full()}
      else={
        <ResizablePanelGroup
          axis="horizontal"
          class="absolute inset-0"
          style={{ pointerEvents: "box-none", zIndex: 2 }}
          handleAccessibilityLabel={t("lumilio.panel.resize")}
          handleClass="bg-border group-hover:bg-border-strong group-active:bg-border-strong group-focus-visible:bg-ring"
        >
          <ResizablePanel style={{ pointerEvents: "none" }} />
          <ResizablePanel
            size={width()}
            minSize={MIN_WIDTH}
            maxSize={MAX_WIDTH}
            onResize={({ size }) => {
              changed = true;
              width.set(clampWidth(size));
              void writePreference(preference, width()).catch(() => undefined);
            }}
          >
            {content()}
          </ResizablePanel>
        </ResizablePanelGroup>
      }
    >
      <Sheet open title={t("lumilio.dock.title")} widthClass="w-full" hideHeader padded={false} onClose={closePanel}>
        {content()}
      </Sheet>
    </If>
  );
}
