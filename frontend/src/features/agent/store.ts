// web/'s chatStore, first slice: one thread of turns, shared by the island
// and the panel. A turn streams the Agent's answer; a paused action waits for
// the person's Confirm or Cancel and resumes the same run; Stop cancels the
// exact run; receipts of confirmed actions arrive on the side channel, or are
// read back from the effect when the stream ends without one.
import { signal } from "nsh";
import { t } from "nsh/i18n";
import { localizeAPIProblem } from "../../lib/problem";
import { cancelRun, effectStatus, streamAgent, type EffectReceipt, type Interrupt, type RunStatus } from "./stream";

export type TurnStatus = "running" | "awaiting" | "completed" | "failed" | "stopped";

export type Mode = "free" | "review" | "organize" | "analyze" | "curate";
export type Mention = { type: "person" | "album" | "pin" | "camera" | "lens"; id: string; label: string };

export interface Turn {
  id: number;
  query: string;
  /** The scope the turn was sent with (web/'s turn snapshot). */
  mode: Mode;
  mentions: Mention[];
  /** Mentions the Server did not bind (no longer available). */
  dropped: string[];
  text: string;
  status: TurnStatus;
  receipts: EffectReceipt[];
  widgets: { refId: string; widget: string; title?: string }[];
  confirm?: { interrupt: Interrupt; state: "pending" | "submitting" | "done"; approved?: boolean };
  error?: string;
}

export const turns = signal<Turn[]>([]);
export const panelOpen = signal(false);
export const islandActive = signal(false);
export const islandExpanded = signal(false);
export const generating = signal(false);
/** A modal viewer is open and shows the panel beside it (the Shell's steps aside). */
export const viewerHostsPanel = signal(false);
/** What the conversation is about (web/'s context items): the asset being viewed. */
export type ContextItem = { type: "viewing" | "selection"; label: string; asset_ids: string[] };
export const context = signal<ContextItem[]>([]);

/** web/'s "Ask Lumilio about this asset": the panel opens with the asset as context. */
export function askAbout(item: ContextItem) {
  context.set([item]);
  panelOpen.set(true);
}

let threadId: string | undefined;
let runId: string | undefined;
let controller: AbortController | null = null;
let nextId = 1;

/** The thread's id, once the Server named it (a selection is read in its thread). */
export const currentThreadId = () => threadId;
/** How the Agent opens a page (the Shell gives it its navigate). */
let openPage: (path: string) => void = () => undefined;
export const setAgentNavigator = (navigate: (path: string) => void) => {
  openPage = navigate;
};
export const agentNavigate = (path: string) => openPage(path);

export const lastTurn = () => turns()[turns().length - 1] ?? null;

function update(id: number, change: (turn: Turn) => Turn) {
  turns.set(turns().map((turn) => (turn.id === id ? change(turn) : turn)));
}

function callbacks(id: number) {
  return {
    onSession: (thread: string, run: string, dropped: { id: string; type: string }[]) => {
      threadId = thread;
      runId = run;
      if (dropped.length) update(id, (turn) => ({ ...turn, dropped: dropped.map((mention) => `${mention.type}:${mention.id}`) }));
    },
    onRunStatus: (run: string, status: RunStatus) => {
      runId = run;
      if (status === "awaiting_confirmation") update(id, (turn) => ({ ...turn, status: "awaiting" }));
      else if (status === "completed") update(id, (turn) => ({ ...turn, status: turn.status === "awaiting" ? turn.status : "completed" }));
      else if (status === "failed") update(id, (turn) => ({ ...turn, status: "failed" }));
      else if (status === "cancelled") update(id, (turn) => ({ ...turn, status: "stopped" }));
    },
    onChunk: (output: string) => update(id, (turn) => ({ ...turn, text: turn.text + output })),
    onInterrupt: (interrupt: Interrupt) => update(id, (turn) => ({ ...turn, status: "awaiting", confirm: { interrupt, state: "pending" } })),
    onReceipt: (receipt: EffectReceipt) => update(id, (turn) => (turn.receipts.some((r) => r.effect_id === receipt.effect_id) ? turn : { ...turn, receipts: [...turn.receipts, receipt] })),
    onWidget: (widget: { refId: string; widget: string; title?: string }) => update(id, (turn) => ({ ...turn, widgets: [...turn.widgets, widget] })),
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
    }
  }
  // A stream that ended while still marked running finished without a status.
  update(id, (turn) => (turn.status === "running" ? { ...turn, status: mine.signal.aborted ? "stopped" : "completed" } : turn));
}

/** Sends a message in the thread (a new thread when there is none), with its scope. */
export async function send(query: string, scope: { mode?: Mode; mentions?: Mention[]; context?: ContextItem[] } = {}) {
  const text = query.trim();
  if (!text || generating()) return;
  const id = nextId++;
  const mode = scope.mode ?? "free";
  const mentions = scope.mentions ?? [];
  turns.set([...turns(), { id, query: text, mode, mentions, dropped: [], text: "", status: "running", receipts: [], widgets: [] }]);
  const items = scope.context ?? context();
  islandExpanded.set(false);
  await run(id, "/api/v1/agent/chat", {
    mode,
    query: text,
    thread_id: threadId,
    ...(mentions.length ? { mentions } : {}),
    ...(items.length ? { context: items } : {}),
  });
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
  if (!threadId || !runId || !turn) return;
  try {
    await cancelRun(threadId, runId);
  } finally {
    controller?.abort();
    update(turn.id, (current) => ({ ...current, status: "stopped" }));
  }
}

/** A new conversation: the next message starts a thread. */
export function reset() {
  controller?.abort();
  threadId = undefined;
  runId = undefined;
  turns.set([]);
  islandExpanded.set(false);
}
