import {
  lazy,
  Suspense,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent as ReactKeyboardEvent,
  type PointerEvent as ReactPointerEvent,
} from "react";
import { createPortal } from "react-dom";
import { Link } from "react-router-dom";
import { Maximize2, Minimize2, RotateCcw, X } from "lucide-react";
import {
  AgentComposer,
  Alert,
  Appear,
  Button,
  cx,
  Icon,
  IconButton,
  OverlayLayer,
  Spinner,
  Swap,
  TabPanel,
  Tabs,
  Tooltip,
  type IslandMention,
} from "@lumilio/ui";
import { useAuth } from "@/features/auth";
import { useCapabilities } from "@/lib/capabilities/useCapabilities";
import { useContextStore } from "@/lib/assistant";
import { localizeAPIProblem } from "@/lib/http-commons/problem";
import { useI18n } from "@/lib/i18n.tsx";
import { useAgentPins } from "../../api/pins";
import { useNarrowViewport } from "../../hooks/useNarrowViewport";
import { resolveAgentAvailability, type AgentUIAvailability } from "../../model/availability";
import type { AgentMode } from "../../model/chatTypes";
import { LumilioAgentStrings } from "../../modules/agentStrings";
import {
  toMentionPayload,
  useMentionCandidates,
} from "../../modules/mentions/useMentionCandidates";
import { useSlashMacros } from "../../modules/slash/slashMacros";
import {
  PANEL_MAX_WIDTH,
  PANEL_MIN_WIDTH,
  clampPanelWidth,
  usePanelStore,
  type PanelTab,
} from "../../state/panelStore";
import { useLumilioChatStore } from "../../state/chatStore";
import { PinsView } from "../pins/PinsView";

const ChatMessages = lazy(() =>
  import("./ChatMessages").then((module) => ({ default: module.ChatMessages })),
);

const FOCUSABLE =
  'button:not([disabled]), a[href], input:not([disabled]), textarea:not([disabled]), select:not([disabled]), [tabindex]:not([tabindex="-1"])';
const KEY_STEP = 16;

/** Compact token formatting: 856 becomes "856", 12480 becomes "12.5k". */
function formatTokens(count: number): string {
  if (count < 1000) return String(count);
  return `${(count / 1000).toFixed(1).replace(/\.0$/, "")}k`;
}

/** The assistant's triangle. Static; it turns only while the assistant works,
 * about its own centre of mass, and not at all under reduced motion. */
function AssistantGlyph({ working }: { working: boolean }) {
  return (
    <span
      aria-hidden
      className={cx("inline-flex shrink-0 text-fg-muted", working && "motion-safe:animate-spin")}
      style={working ? { animationDuration: "2.4s", transformOrigin: "50% 62.5%" } : undefined}
    >
      <Icon name="assistant" size={16} />
    </span>
  );
}

/** Whether the person can still reach the assistant, as a sentence. */
function useUnavailableReason(availability: AgentUIAvailability): string | null {
  const { t } = useI18n();
  switch (availability) {
    case "checking":
      return t("lumilio.agent.checking", "Checking whether the assistant is available.");
    case "disabled":
      return t(
        "lumilio.agent.disabled",
        "The assistant is turned off, and everything else works without it.",
      );
    case "not_configured":
      return t(
        "lumilio.agent.notConfigured",
        "The assistant is not set up yet, and everything else works without it.",
      );
    case "unreachable":
      return t(
        "lumilio.agent.unreachable",
        "The assistant could not be reached, and everything else works without it.",
      );
    default:
      return null;
  }
}

interface AssistantPanelViewProps {
  onClose: () => void;
}

/**
 * The assistant panel: a docked right column that pushes the page, 400 px by
 * default and resizable from its left edge, maximised to fill the content
 * area, or a full-screen layer below 1024 px. Chat and Pins are its two tabs.
 * It sits on `z-agent`, so over the asset viewer it overlays the right side.
 */
export function AssistantPanelView(props: AssistantPanelViewProps) {
  return (
    <LumilioAgentStrings>
      <PanelView {...props} />
    </LumilioAgentStrings>
  );
}

function PanelView({ onClose }: AssistantPanelViewProps) {
  const { t } = useI18n();
  const { user } = useAuth();
  const narrow = useNarrowViewport();
  const quickActions = useSlashMacros();
  const panelRef = useRef<HTMLElement>(null);
  const restoreFocusRef = useRef<HTMLElement | null>(null);

  const width = usePanelStore((s) => s.width);
  const setWidth = usePanelStore((s) => s.setWidth);
  const maximisedState = usePanelStore((s) => s.maximised);
  const setMaximised = usePanelStore((s) => s.setMaximised);
  const tab = usePanelStore((s) => s.tab);
  const setTab = usePanelStore((s) => s.setTab);
  const maximised = maximisedState && !narrow;
  const [dragWidth, setDragWidth] = useState<number | null>(null);
  const shownWidth = dragWidth ?? width;

  // A quick-action mode applies to one immutable turn. It is cleared only after
  // that turn is handed to the store, so a later question never silently
  // inherits a previous tool-subset constraint.
  const [activeMode, setActiveMode] = useState<Exclude<AgentMode, "free"> | null>(null);
  const [mentions, setMentions] = useState<IslandMention[]>([]);

  const contributions = useContextStore((s) => s.contributions);
  const excluded = useContextStore((s) => s.excluded);
  const snapshotForSend = useContextStore((s) => s.snapshotForSend);
  const clearExclusions = useContextStore((s) => s.clearExclusions);
  const exclude = useContextStore((s) => s.exclude);
  const activeContributions = useMemo(
    () => [...contributions.values()].filter((c) => !excluded.has(c.id)),
    [contributions, excluded],
  );

  const messages = useLumilioChatStore((s) => s.messages);
  const isGenerating = useLumilioChatStore((s) => s.isGenerating);
  const isStopping = useLumilioChatStore((s) => s.isStopping);
  const awaitingConfirmation = useLumilioChatStore((s) => s.awaitingConfirmation);
  const connectionError = useLumilioChatStore((s) => s.connectionError);
  const usage = useLumilioChatStore((s) => s.usage);
  const sendMessage = useLumilioChatStore((s) => s.sendMessage);
  const newConversation = useLumilioChatStore((s) => s.newConversation);
  const stopGeneration = useLumilioChatStore((s) => s.stopGeneration);
  const canRetry = useLumilioChatStore((s) => s.canRetry);
  const retryLastMessage = useLumilioChatStore((s) => s.retryLastMessage);

  const capabilitiesQuery = useCapabilities(5000);
  const availability = resolveAgentAvailability({
    server: capabilitiesQuery.capabilities?.llm.availability,
    isLoading: capabilitiesQuery.isLoading,
    isError: capabilitiesQuery.isError,
    isGenerating,
    hasRuntimeError: Boolean(connectionError),
  });
  const unavailableReason = useUnavailableReason(availability);
  const pinsQuery = useAgentPins(unavailableReason === null);

  const connectionErrorCopy = connectionError
    ? localizeAPIProblem(
        connectionError,
        t,
        t("lumilio.chat.connectionFailed", "The assistant could not complete this request."),
      )
    : null;

  const stateLabel: Record<AgentUIAvailability, string> = {
    checking: t("lumilio.dock.checking", "Checking availability"),
    disabled: t("lumilio.dock.disabled", "Disabled"),
    not_configured: t("lumilio.dock.notConfigured", "Not configured"),
    ready: t("lumilio.dock.ready", "Ready"),
    busy: t("lumilio.dock.busy", "Working"),
    degraded: t("lumilio.dock.degraded", "Needs attention"),
    unreachable: t("lumilio.dock.unreachable", "Unavailable"),
  };
  const stateTone =
    availability === "unreachable"
      ? "text-danger"
      : availability === "degraded"
        ? "text-warning"
        : "text-fg-subtle";

  // Focus moves in on open and returns to the toggle on close.
  useEffect(() => {
    restoreFocusRef.current =
      document.activeElement instanceof HTMLElement ? document.activeElement : null;
    panelRef.current?.focus();
    return () => {
      const restore = restoreFocusRef.current;
      restoreFocusRef.current = null;
      if (restore?.isConnected) restore.focus();
    };
  }, []);

  // The composer is disabled until availability is known; once it can take
  // text and focus has not gone elsewhere, it takes the focus.
  const canType = unavailableReason === null;
  useEffect(() => {
    if (!canType) return;
    const panel = panelRef.current;
    const active = document.activeElement;
    if (active && active !== document.body && active !== panel) return;
    panel?.querySelector<HTMLElement>("textarea:not([disabled])")?.focus();
  }, [canType]);

  const onKeyDown = (event: ReactKeyboardEvent<HTMLElement>) => {
    const panel = panelRef.current;
    // Events from a portaled menu bubble through React but live outside the panel.
    if (!panel || !(event.target instanceof Node) || !panel.contains(event.target)) return;
    if (event.key === "Escape" && !event.defaultPrevented) {
      event.preventDefault();
      onClose();
      return;
    }
    if (event.key !== "Tab" || !narrow) return;
    const focusable = [...panel.querySelectorAll<HTMLElement>(FOCUSABLE)].filter(
      (item) => item.getClientRects().length > 0,
    );
    if (focusable.length === 0) {
      event.preventDefault();
      panel.focus();
      return;
    }
    const first = focusable[0];
    const last = focusable[focusable.length - 1];
    if (event.shiftKey && document.activeElement === first) {
      event.preventDefault();
      last.focus();
    } else if (!event.shiftKey && document.activeElement === last) {
      event.preventDefault();
      first.focus();
    }
  };

  // Resize from the left edge: pointer drag, or arrow keys when focused.
  const dragRef = useRef<{ startX: number; startWidth: number } | null>(null);
  const onResizeDown = (event: ReactPointerEvent<HTMLDivElement>) => {
    event.currentTarget.setPointerCapture(event.pointerId);
    dragRef.current = { startX: event.clientX, startWidth: width };
  };
  const onResizeMove = (event: ReactPointerEvent<HTMLDivElement>) => {
    const drag = dragRef.current;
    if (!drag) return;
    setDragWidth(clampPanelWidth(drag.startWidth + (drag.startX - event.clientX)));
  };
  const onResizeUp = () => {
    if (dragRef.current && dragWidth !== null) setWidth(dragWidth);
    dragRef.current = null;
    setDragWidth(null);
  };
  const onResizeKey = (event: ReactKeyboardEvent<HTMLDivElement>) => {
    const current = usePanelStore.getState().width;
    if (event.key === "ArrowLeft") setWidth(current + KEY_STEP);
    else if (event.key === "ArrowRight") setWidth(current - KEY_STEP);
    else return;
    event.preventDefault();
  };

  const mentionCandidates = useMentionCandidates(unavailableReason === null);
  const modes = useMemo(
    () =>
      quickActions.map((action) => ({
        id: action.mode,
        label: action.label,
        description: action.description,
      })),
    [quickActions],
  );

  const handleSubmit = useCallback(
    (value: string) => {
      setTab("chat");
      void sendMessage(value, {
        context: snapshotForSend(),
        mentions: mentions.map(toMentionPayload),
        mode: activeMode ?? "free",
      });
      setActiveMode(null);
      setMentions([]);
      clearExclusions();
    },
    [sendMessage, snapshotForSend, clearExclusions, setTab, activeMode, mentions],
  );

  const canOpenSettings = user?.role === "admin" && availability !== "unreachable";
  const settingsLink = canOpenSettings ? (
    <Link
      to="/settings/assistant"
      className="text-accent-text underline-offset-2 hover:underline"
      onClick={narrow ? onClose : undefined}
    >
      {t("lumilio.chat.openAiSettings", "Open Assistant settings")}
    </Link>
  ) : null;

  const showNotice = unavailableReason !== null && messages.length === 0;
  const tabs: { value: PanelTab; label: string; count?: number }[] = [
    { value: "chat", label: t("lumilio.tabs.chat", "Chat") },
    { value: "pins", label: t("lumilio.tabs.pins", "Pins"), count: pinsQuery.data?.length },
  ];

  const resizable = !narrow && !maximised;
  const stateWord = (
    <Swap
      swapKey={availability}
      variant="roll"
      enterDelay={0}
      itemClassName={cx("truncate text-caption", stateTone)}
    >
      {stateLabel[availability]}
    </Swap>
  );

  const panel = (
    <OverlayLayer level="lightbox">
      <aside
        ref={panelRef}
        id="lumilio-chat-dock-panel"
        role={narrow ? "dialog" : "complementary"}
        aria-modal={narrow ? true : undefined}
        aria-labelledby="lumilio-chat-dock-title"
        tabIndex={-1}
        onKeyDown={onKeyDown}
        className={cx(
          "z-agent flex min-h-0 flex-col bg-bg text-fg outline-none",
          narrow ? "fixed inset-0" : "relative shrink-0 border-l border-border",
        )}
        style={
          narrow
            ? undefined
            : maximised
              ? { flex: "1 0 100%" }
              : { width: shownWidth, flex: "0 0 auto" }
        }
      >
        {resizable && (
          <div
            role="separator"
            aria-orientation="vertical"
            aria-label={t("lumilio.panel.resize", "Resize the assistant panel")}
            aria-valuemin={PANEL_MIN_WIDTH}
            aria-valuemax={PANEL_MAX_WIDTH}
            aria-valuenow={shownWidth}
            tabIndex={0}
            onPointerDown={onResizeDown}
            onPointerMove={onResizeMove}
            onPointerUp={onResizeUp}
            onPointerCancel={onResizeUp}
            onKeyDown={onResizeKey}
            className={cx(
              "absolute inset-y-0 -left-1 z-10 w-2 cursor-col-resize touch-none",
              "after:absolute after:inset-y-0 after:left-1 after:w-px after:bg-transparent",
              "after:transition-[background-color] after:duration-fast hover:after:bg-border-strong",
              dragWidth !== null && "after:bg-border-strong",
            )}
          />
        )}

        <header className="flex h-12 shrink-0 items-center gap-2 border-b border-border pr-2 pl-4">
          <AssistantGlyph working={availability === "busy"} />
          <div className="flex min-w-0 flex-1 flex-col">
            <h2 id="lumilio-chat-dock-title" className="truncate text-body font-medium">
              {t("lumilio.dock.title", "Assistant")}
            </h2>
            {usage ? (
              <Tooltip
                content={t("lumilio.dock.usageHint", {
                  defaultValue:
                    "Last model call: {{prompt}} context + {{completion}} output tokens",
                  prompt: formatTokens(usage.promptTokens),
                  completion: formatTokens(usage.completionTokens),
                })}
                side="bottom"
                align="start"
              >
                {stateWord}
              </Tooltip>
            ) : (
              stateWord
            )}
          </div>
          {messages.length > 0 && (
            <IconButton
              label={t("lumilio.chat.newConversation", "New conversation")}
              icon={<RotateCcw />}
              onClick={() => void newConversation()}
            />
          )}
          {!narrow && (
            <IconButton
              label={
                maximised
                  ? t("lumilio.panel.restore", "Restore panel size")
                  : t("lumilio.panel.maximise", "Maximise the panel")
              }
              icon={maximised ? <Minimize2 /> : <Maximize2 />}
              onClick={() => setMaximised(!maximised)}
            />
          )}
          <IconButton
            label={t("lumilio.dock.close", "Close")}
            icon={<X />}
            aria-controls="lumilio-chat-dock-panel"
            onClick={onClose}
          />
        </header>

        {showNotice ? (
          <div className="flex flex-col items-start gap-3 p-4">
            <p className="flex items-center gap-2 text-body text-fg-muted">
              {availability === "checking" && <Spinner size={16} label={null} />}
              <span>
                <span>{unavailableReason}</span> {settingsLink}
              </span>
            </p>
          </div>
        ) : (
          <>
            <Tabs
              idPrefix="assistant"
              aria-label={t("lumilio.tabs.label", "Assistant views")}
              value={tab}
              onValueChange={(next) => setTab(next as PanelTab)}
              tabs={tabs}
              className="shrink-0 px-4"
            />
            <TabPanel
              idPrefix="assistant"
              value="chat"
              active={tab}
              className="flex min-h-0 flex-1 flex-col outline-none"
            >
              <div data-lumilio-chat-scroll className="min-h-0 flex-1 overflow-y-auto">
                {unavailableReason && (
                  <div className="p-4 pb-0">
                    <Alert tone="warning">
                      <span>{unavailableReason}</span> {settingsLink}
                    </Alert>
                  </div>
                )}
                {connectionErrorCopy && (
                  <div className="p-4 pb-0">
                    <Alert
                      tone="danger"
                      action={
                        canRetry && !unavailableReason ? (
                          <Button
                            size="sm"
                            leadingIcon={<RotateCcw />}
                            onClick={() => void retryLastMessage()}
                          >
                            {t("lumilio.chat.retry", "Retry")}
                          </Button>
                        ) : undefined
                      }
                    >
                      {connectionErrorCopy}
                    </Alert>
                  </div>
                )}
                {messages.length === 0 ? (
                  <Appear className="flex flex-col gap-4 p-4">
                    <p className="text-body text-fg-muted">
                      {t("lumilio.chat.empty", "Ask about your assets, or choose a quick action.")}
                    </p>
                    <ul className="divide-y divide-border overflow-hidden rounded-lg border border-border">
                      {quickActions.map((action) => {
                        const active = activeMode === action.mode;
                        return (
                          <li key={action.id}>
                            <button
                              type="button"
                              aria-pressed={active}
                              className={cx(
                                "flex w-full flex-col items-start gap-0.5 px-3 py-2 text-left",
                                "transition-[background-color] duration-fast ease-enter",
                                active ? "bg-accent-soft" : "hover:bg-hover",
                              )}
                              onClick={() =>
                                setActiveMode((cur) => (cur === action.mode ? null : action.mode))
                              }
                            >
                              <span
                                className={cx(
                                  "text-body font-medium",
                                  active ? "text-accent-text" : "text-fg",
                                )}
                              >
                                {action.label}
                              </span>
                              <span className="text-caption text-fg-muted">
                                {action.description}
                              </span>
                            </button>
                          </li>
                        );
                      })}
                    </ul>
                    <p className="text-caption text-fg-subtle">
                      {t(
                        "lumilio.chat.sessionDisclosure",
                        "This conversation is temporary. Pins and completed actions are kept.",
                      )}
                    </p>
                  </Appear>
                ) : (
                  <Suspense
                    fallback={
                      <div className="flex min-h-32 items-center justify-center">
                        <Spinner size={20} />
                      </div>
                    }
                  >
                    <ChatMessages messages={messages} isGenerating={isGenerating} />
                  </Suspense>
                )}
              </div>
            </TabPanel>
            <TabPanel
              idPrefix="assistant"
              value="pins"
              active={tab}
              className="min-h-0 flex-1 overflow-y-auto outline-none"
            >
              <PinsView wide={maximised} onOpenPin={narrow ? onClose : undefined} />
            </TabPanel>
            <div className="shrink-0 border-t border-border p-3">
              <AgentComposer
                className="mx-auto w-full max-w-3xl"
                modes={modes}
                mode={activeMode}
                onModeChange={(mode) => setActiveMode(mode as Exclude<AgentMode, "free"> | null)}
                mentionOptions={mentionCandidates.candidates}
                mentions={mentions}
                onMentionsChange={setMentions}
                context={activeContributions.map((item) => ({ id: item.id, label: item.label }))}
                onRemoveContext={exclude}
                state={isGenerating ? "running" : awaitingConfirmation ? "approval" : "idle"}
                stopping={isStopping}
                disabled={Boolean(unavailableReason)}
                placeholder={unavailableReason ?? undefined}
                notice={
                  mentionCandidates.failed ? (
                    <Alert tone="warning">
                      {t(
                        "lumilio.mention.partialFailure",
                        "Some mention sources are unavailable. Existing selections can still be sent.",
                      )}
                    </Alert>
                  ) : undefined
                }
                onSubmit={handleSubmit}
                onStop={() => void stopGeneration()}
              />
            </div>
          </>
        )}
      </aside>
    </OverlayLayer>
  );

  return narrow ? createPortal(panel, document.body) : panel;
}
