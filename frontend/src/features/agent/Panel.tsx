// web/'s AgentPanelView. Both hosts share the conversation and size. A viewer
// is an overlay, so its copy must mount inside that overlay to receive presses
// and keyboard input.
import { cleanup, computed, keymap, PanResponder, reduceMotion, Scroll, signal, Text, untracked, View, windowSize } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Icon, IconButton, Pressable, Spinner, TextLink } from "lumilio-ui";
import { motion } from "lumilio-ui/motion";
import { Tooltip } from "lumilio-ui/overlays";
import { AgentComposer, type AgentComposerState, type IslandMention } from "lumilio-ui/agent";
import { activeContext, exclude } from "../../lib/agent/contextStore";
import { readPreference, writePreference } from "../../platform/storage";
import { user } from "../auth";
import { TurnView } from "./TurnView";
import {
  availability,
  isPickedMode,
  loadMentionCandidates,
  mentionCandidates,
  mentionsFailed,
  modeOptions,
  refreshAgentAvailability,
  toMention,
  type AgentAvailability,
} from "./composer";
import { agentNavigate, canRetry, closePanel, generating, lastTurn, maximised, panelOpen, reset, retry, send, stop, stopping, turns, usage, viewerHostsPanel } from "./store";

const preference = "lumilio.agent.panel";
const MIN_WIDTH = 320;
const MAX_WIDTH = 640;
const DEFAULT_WIDTH = 400;
const KEY_STEP = 16;
/** web/'s useCapabilities(5000) while the panel is open. */
const AVAILABILITY_POLL_MS = 5000;
const width = signal(DEFAULT_WIDTH);
const clampWidth = (value: number) => (Number.isFinite(value) ? Math.max(MIN_WIDTH, Math.min(MAX_WIDTH, Math.round(value))) : DEFAULT_WIDTH);
let changed = false;

// Viewer arrow shortcuts yield while this handle owns keyboard focus.
export const resizingPanel = signal(false);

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
const panelState = computed<PanelState>(() =>
  availability() !== "ready" ? availability() : generating() ? "busy" : lastTurn()?.error ? "degraded" : "ready",
);
const stateWords: Record<PanelState, () => string> = {
  checking: () => t("lumilio.dock.checking"),
  disabled: () => t("lumilio.dock.disabled"),
  not_configured: () => t("lumilio.dock.notConfigured"),
  ready: () => t("lumilio.dock.ready"),
  busy: () => t("lumilio.dock.busy"),
  degraded: () => t("lumilio.dock.degraded"),
  unreachable: () => t("lumilio.dock.unreachable"),
};

function SizeHandle() {
  cleanup(() => resizingPanel.set(false));
  const hovered = signal(false);
  const dragging = signal(false);
  let start = DEFAULT_WIDTH;
  const persist = () => {
    changed = true;
    dragging.set(false);
    void writePreference(preference, width()).catch(() => undefined);
  };
  const pan = PanResponder.create({
    onStartShouldSetPanResponder: () => true,
    onPanResponderGrant: () => {
      start = width();
      changed = true;
      dragging.set(true);
    },
    onPanResponderMove: (_, gesture) => width.set(clampWidth(start - gesture.dx)),
    onPanResponderRelease: persist,
    onPanResponderTerminate: persist,
  });

  const adjust = (delta: number) => {
    width.set(clampWidth(width() + delta));
    persist();
  };

  // web/'s separator: an 8 px grip over the left edge whose 1 px line shows
  // on hover and while dragging; the arrow keys widen and narrow it.
  return (
    <View {...pan.panHandlers} role="adjustable" accessibilityLabel={t("lumilio.panel.resize")}
      accessibilityValue={{ min: MIN_WIDTH, max: MAX_WIDTH, now: width() }}
      focusable onFocus={() => resizingPanel.set(true)} onBlur={() => resizingPanel.set(false)}
      onMouseEnter={() => hovered.set(true)} onMouseLeave={() => hovered.set(false)}
      onKeyDown={(event) => {
        if (event.key === "ArrowLeft" || event.key === "left") adjust(KEY_STEP);
        if (event.key === "ArrowRight" || event.key === "right") adjust(-KEY_STEP);
      }}
      class="absolute inset-y-0 -left-1 w-2 focus-visible:outline-2 focus-visible:outline-ring" style={{ cursor: "col-resize" }}>
      <View class={`absolute inset-y-0 left-1 w-px ${motion.colors} ${hovered() || dragging() ? "bg-border-strong" : ""}`} />
    </View>
  );
}

export function AgentPanel(props: { inViewer?: boolean }) {
  return (
    <If when={panelOpen() && (props.inViewer || !viewerHostsPanel())}>
      <PanelContent />
    </If>
  );
}

/** web/'s AgentGlyph: the grease pencil turns only while the Agent works, and not under reduced motion. */
function AgentGlyph(props: { working: boolean }) {
  const spin = () => props.working && !reduceMotion();
  return (
    <View accessibilityElementsHidden class="shrink-0 text-fg-muted"
      style={{ animationName: spin() ? "spin" : "none", animationDuration: 2400, animationIterationCount: "infinite", animationTimingFunction: "linear", transformOrigin: "50% 62.5%" }}>
      <Icon name="ai" />
    </View>
  );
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
        <TextLink label={t("lumilio.chat.openAiSettings")} onPress={() => {
          if (props.narrow) closePanel();
          agentNavigate("/settings/ai");
        }} />
      </If>
    </View>
  );
}

function Status() {
  const format = (count: number) => (count < 1000 ? String(count) : String(Number((count / 1000).toFixed(1))) + "k");
  // web/'s tone: danger when unreachable, warning when degraded, else subtle.
  const label = () => (
    <Text class={`truncate text-xs ${panelState() === "unreachable" ? "text-danger" : panelState() === "degraded" ? "text-warning" : "text-fg-subtle"}`}>
      {stateWords[panelState()]()}
    </Text>
  );
  return (
    <If when={usage()} else={label()}>
      {(tokens) => (
        <Tooltip text={t("lumilio.dock.usageHint", { prompt: format(tokens().promptTokens), completion: format(tokens().completionTokens) })}>
          {label()}
        </Tooltip>
      )}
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
  if (!changed) void readPreference(preference, DEFAULT_WIDTH).then((value) => {
    if (!changed) width.set(clampWidth(value));
  }, () => undefined);
  keymap.bind("escape", closePanel);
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

  return (
    <View web={{ element: "aside" }} role={narrow() ? "dialog" : undefined} accessibilityLabel={t("lumilio.dock.title")}
      class={`absolute inset-y-0 right-0 min-h-0 bg-bg text-fg ${full() ? "left-0" : "border-l border-border"}`}
      style={{ width: full() ? windowSize().width : width(), zIndex: 2 }}>
      <View class="h-12 shrink-0 flex-row items-center gap-2 border-b border-border pl-4 pr-2">
        <AgentGlyph working={panelState() === "busy"} />
        <View class="min-w-0 flex-1">
          <Text role="header" accessibilityLevel={2} class="truncate text-sm font-medium text-fg">{t("lumilio.dock.title")}</Text>
          <Status />
        </View>
        <If when={turns().length > 0}>
          <IconButton label={t("lumilio.chat.newConversation")} icon={<Icon name="lucide/rotate-ccw" />} onPress={reset} />
        </If>
        <If when={!narrow()}>
          <IconButton label={maximised() ? t("lumilio.panel.restore") : t("lumilio.panel.maximise")}
            icon={<Icon name={maximised() ? "lucide/minimize-2" : "lucide/maximize-2"} />} onPress={() => maximised.set(!maximised())} />
        </If>
        <IconButton label={t("lumilio.dock.close")} icon={<Icon name="lucide/x" />} onPress={closePanel} />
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
              <Alert tone="warning"><Reason narrow={narrow()} /></Alert>
            </If>
            {/* web/'s connection error: the last turn's, above the conversation. */}
            <If when={lastTurn()?.error}>
              {(error) => (
                <Alert tone="danger" action={unavailableReason() === null && lastTurn() && canRetry(lastTurn()!)
                  ? <Button size="sm" leadingIcon="lucide/rotate-ccw" label={t("lumilio.chat.retry")} onPress={() => retry(lastTurn()!)} />
                  : undefined}>
                  {error()}
                </Alert>
              )}
            </If>
            <If when={turns().length === 0}>
              <Text class="text-sm text-fg-muted">{t("lumilio.chat.empty")}</Text>
              <View class="overflow-hidden rounded-lg border border-border">
                <Each of={modeOptions()} key={(item) => item.id}>
                  {(item, index) => (
                    <Pressable label={item().label} pressed={mode() === item().id}
                      class={`gap-0.5 px-3 py-2 active:bg-active ${index() ? "border-t border-border" : ""} ${mode() === item().id ? "bg-accent-soft" : "hover:bg-hover"}`}
                      onPress={() => mode.set(mode() === item().id ? null : item().id)}>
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
              modes={modeOptions()} mode={mode()} onModeChange={mode.set}
              mentionOptions={mentionCandidates()} mentions={mentions()} onMentionsChange={mentions.set}
              onOpenMentions={loadMentionCandidates}
              context={activeContext()} onRemoveContext={exclude}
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
      <If when={!full()}><SizeHandle /></If>
    </View>
  );
}
