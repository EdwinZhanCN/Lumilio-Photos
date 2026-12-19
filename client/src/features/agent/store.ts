// web/'s chatStore, first slice: one thread of turns, shared by the island
// and the panel. A turn streams the Agent's answer; a paused action waits for
// the person's Confirm or Cancel and resumes the same run; Stop cancels the
// exact run; receipts of confirmed actions arrive on the side channel, or are
// read back from the effect when the stream ends without one.
import { clearExclusions, include, resetSession, snapshotForSend } from "../../lib/agent/contextStore";
import { resetComposer } from "./composer";
import { signal } from "nsh";
import { t } from "nsh/i18n";
import { localizeAPIProblem } from "../../lib/problem";
import { openExternal } from "../../platform/download";
import { cancelRun, effectStatus, streamAgent, type EffectReceipt, type Interrupt, type RunStatus, type ToolStep, type Widget } from "./stream";

export type TurnStatus = "running" | "awaiting" | "completed" | "failed" | "stopped";

export type Mode = "free" | "review" | "organize" | "analyze" | "curate";
export type Mention = { type: "person" | "album" | "pin" | "camera" | "lens"; id: string; label: string };

export interface Turn {
  id: number;
  query: string;
  /** The scope the turn was sent with (web/'s turn snapshot). */
  mode: Mode;
  mentions: Mention[];
  context?: ContextItem[];
  /** Mentions the Server did not bind (no longer available). */
  dropped: string[];
  text: string;
  status: TurnStatus;
  receipts: EffectReceipt[];
  /** The run's tool steps in the order they started. */
  tools: ToolStep[];
  widgets: Widget[];
  confirm?: { interrupt: Interrupt; state: "pending" | "submitting" | "done"; approved?: boolean };
  error?: string;
}

export const turns = signal<Turn[]>([]);
export const panelOpen = signal(false);
export const islandActive = signal(false);
export const islandExpanded = signal(false);
export const generating = signal(false);
/** Stop was pressed and the run is not over yet (web/'s isStopping). */
export const stopping = signal(false);
/** A modal viewer is open and shows the panel beside it (the Shell's steps aside). */
export const viewerHostsPanel = signal(false);
/** What the conversation is about (web/'s context items): the asset being viewed. */
export type ContextItem = { type: "viewing" | "selection"; label: string; asset_ids: string[] };
export const usage = signal<{ promptTokens: number; completionTokens: number } | null>(null);
export const maximised = signal(false);

/** web/'s "Ask Lumilio about this asset": the panel opens with the asset as context. */
export function askAbout() {
  include("carousel-viewing");
  panelOpen.set(true);
}

let threadId: string | undefined;
let runId: string | undefined;
let controller: AbortController | null = null;
let nextId = 1;
/** Stop pressed before the Server named the run: stop it once it does. */
let stopWhenNamed = false;

/** The thread's id, once the Server named it (a selection is read in its thread). */
export const currentThreadId = () => threadId;
/** How the Agent opens a page (the Shell gives it its navigate). */
let openPage: (path: string) => void = () => undefined;
export const setAgentNavigator = (navigate: (path: string) => void) => {
  openPage = navigate;
};
export const agentNavigate = (path: string) => openPage(path);

/**
 * A link in a reply (web/'s LinkBlock): a path of the app opens through the
 * Shell's navigation, a web page or a mail address outside the app. Anything
 * else (an anchor of the reply, another scheme) opens nothing.
 */
export function openReplyLink(url: string) {
  if (url.startsWith("/") && !url.startsWith("//")) agentNavigate(url);
  else if (/^(https?|mailto):/i.test(url)) void openExternal(url);
}

export const lastTurn = () => turns()[turns().length - 1] ?? null;

function update(id: number, change: (turn: Turn) => Turn) {
  if (!turns().some((turn) => turn.id === id)) return;
  turns.set(turns().map((turn) => (turn.id === id ? change(turn) : turn)));
}

/** A run that ended or was stopped leaves no tool step working (web/'s cancelActiveBlocks). */
const settleTools = (turn: Turn): Turn =>
  turn.tools.some((tool) => tool.status === "running")
    ? { ...turn, tools: turn.tools.map((tool) => (tool.status === "running" ? { ...tool, status: "cancelled" as const } : tool)) }
    : turn;

function callbacks(id: number) {
  return {
    onUsage: (tokens: { promptTokens: number; completionTokens: number }) => {
      if (lastTurn()?.id === id) usage.set(tokens);
    },
    onSession: (thread: string, run: string, dropped: { id: string; type: string }[]) => {
      if (lastTurn()?.id !== id) return;
      threadId = thread;
      runId = run;
      if (dropped.length) update(id, (turn) => ({ ...turn, dropped: dropped.map((mention) => `${mention.type}:${mention.id}`) }));
      if (stopWhenNamed) void stop();
    },
    onRunStatus: (run: string, status: RunStatus) => {
      if (lastTurn()?.id !== id) return;
      runId = run;
      if (status === "cancel_requested") stopping.set(true);
      else if (status === "awaiting_confirmation") update(id, (turn) => ({ ...turn, status: "awaiting" }));
      else if (status === "completed") update(id, (turn) => ({ ...turn, status: turn.status === "awaiting" ? turn.status : "completed" }));
      else if (status === "failed") update(id, (turn) => settleTools({ ...turn, status: "failed" }));
      else if (status === "cancelled") update(id, (turn) => settleTools({ ...turn, status: "stopped" }));
    },
    onChunk: (output: string) => update(id, (turn) => ({ ...turn, text: turn.text + output })),
    onInterrupt: (interrupt: Interrupt) => update(id, (turn) => ({ ...turn, status: "awaiting", confirm: { interrupt, state: "pending" } })),
    onReceipt: (receipt: EffectReceipt) => update(id, (turn) => (turn.receipts.some((r) => r.effect_id === receipt.effect_id) ? turn : { ...turn, receipts: [...turn.receipts, receipt] })),
    onWidget: (widget: Widget) => update(id, (turn) => ({ ...turn, widgets: [...turn.widgets, widget] })),
    onTool: (tool: ToolStep) =>
      update(id, (turn) => {
        const at = turn.tools.findIndex((other) => other.executionId === tool.executionId);
        return { ...turn, tools: at < 0 ? [...turn.tools, tool] : turn.tools.map((other, i) => (i === at ? tool : other)) };
      }),
    onError: (problem: unknown) => update(id, (turn) => ({ ...turn, status: "failed", error: localizeAPIProblem(problem, t("apiErrors.agent.operationFailed")) })),
    onDone: () => undefined,
  };
}

async function run(id: number, path: "/api/v1/agent/chat" | "/api/v1/agent/chat/resume", body: unknown) {
  controller?.abort();
  const mine = new AbortController();
  controller = mine;
  generating.set(true);
  try {
    await streamAgent(path, body, callbacks(id), mine.signal);
  } catch (error) {
    if (!mine.signal.aborted) callbacks(id).onError(error);
  } finally {
    if (controller === mine) {
      controller = null;
      generating.set(false);
      stopping.set(false);
      stopWhenNamed = false;
    }
  }
  // A stream that ended while still marked running finished without a status.
  update(id, (turn) => (turn.status === "running" ? settleTools({ ...turn, status: mine.signal.aborted ? "stopped" : "completed" }) : turn));
}

/** Sends a message in the thread (a new thread when there is none), with its scope. */
export async function send(query: string, scope: { mode?: Mode; mentions?: Mention[]; context?: ContextItem[] } = {}) {
  const text = query.trim();
  if (!text || generating() || lastTurn()?.status === "awaiting") return;
  const id = nextId++;
  const mode = scope.mode ?? "free";
  const mentions = scope.mentions ?? [];
  const items = scope.context ?? snapshotForSend();
  runId = undefined;
  turns.set([...turns(), { id, query: text, mode, mentions, context: items, dropped: [], text: "", status: "running", receipts: [], tools: [], widgets: [] }]);
  if (!scope.context) clearExclusions();
  islandExpanded.set(false);
  await run(id, "/api/v1/agent/chat", {
    mode,
    query: text,
    thread_id: threadId,
    ...(mentions.length ? { mentions } : {}),
    ...(items.length ? { context: items } : {}),
  });
}

/** Only an empty failed response is safe to retry. Preserve the original
 * scope even if the user has since selected or opened different assets. */
export function canRetry(turn: Turn) {
  return lastTurn()?.id === turn.id && !generating() && turn.status === "failed" && !!turn.error &&
    !turn.text && !turn.tools.length && !turn.widgets.length && !turn.receipts.length && !turn.confirm;
}

export function retry(turn: Turn) {
  if (!canRetry(turn)) return;
  turns.set(turns().slice(0, -1));
  void send(turn.query, { mode: turn.mode, mentions: turn.mentions, context: turn.context ?? [] });
}

/** Confirms or cancels the paused action and resumes the run (web/'s resumeWithConfirmation). */
export async function resume(approved: boolean) {
  const turn = lastTurn();
  if (!turn?.confirm || turn.confirm.state !== "pending" || !threadId) return;
  const { interrupt } = turn.confirm;
  update(turn.id, (current) => ({ ...current, status: "running", confirm: { ...current.confirm!, state: "submitting", approved } }));
  await run(turn.id, "/api/v1/agent/chat/resume", { thread_id: threadId, targets: { [interrupt.id]: { approved } } });
  update(turn.id, (current) => ({ ...current, confirm: { ...current.confirm!, state: "done" } }));
  // The receipt is the effect's own record: read it when the stream did not carry it.
  const effectId = String(interrupt.info.effect_id ?? interrupt.info.EffectID ?? "");
  const current = turns().find((candidate) => candidate.id === turn.id);
  if (effectId && current && !current.receipts.some((receipt) => receipt.effect_id === effectId)) {
    const status = await effectStatus(threadId, effectId).catch(() => null);
    if (status?.receipt) callbacks(turn.id).onReceipt(status.receipt);
  }
}

/** Stops the exact run, then closes the stream (web/'s stopGeneration). */
export async function stop() {
  const turn = lastTurn();
  if (!turn) return;
  if (!threadId || !runId) {
    // web/: a Stop before the run is named waits for its name.
    if (generating() || turn.status === "awaiting") {
      stopWhenNamed = true;
      stopping.set(true);
    }
    return;
  }
  stopWhenNamed = false;
  stopping.set(true);
  const stream = controller;
  try {
    await cancelRun(threadId, runId);
  } finally {
    stream?.abort();
    update(turn.id, (current) => settleTools({ ...current, status: "stopped" }));
    stopping.set(false);
  }
}

/** A new conversation: the next message starts a thread. */
export function reset() {
  if (threadId && runId && (generating() || lastTurn()?.status === "awaiting")) {
    void cancelRun(threadId, runId).catch(() => undefined);
  }
  controller?.abort();
  usage.set(null);
  controller = null;
  generating.set(false);
  stopping.set(false);
  stopWhenNamed = false;
  // A dropped chip stays dropped until the next send (web/'s newConversation
  // leaves the context bus alone; the session reset clears it).
  threadId = undefined;
  runId = undefined;
  turns.set([]);
  islandExpanded.set(false);
}

/** A music selection's follow-up: refine or save, with the selected tracks attached (web/'s WidgetBlockView). */
export const sendSelection = (title: string | undefined) => (prompt: string, ids: string[]) =>
  void send(prompt, { mode: "curate", context: [{ type: "selection", label: title || t("music.title"), asset_ids: ids }] });


export function closePanel() {
  maximised.set(false);
  panelOpen.set(false);
}

/** End the signed-in lifetime, including asynchronous suggestion lookups. */
export function resetAgentSession() {
  reset();
  resetSession();
  resetComposer();
  closePanel();
  islandActive.set(false);
  viewerHostsPanel.set(false);
  openPage = () => undefined;
}
