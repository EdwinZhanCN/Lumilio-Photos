// web/'s model/trace.ts on the nsh store: a turn read as the steps both agent
// surfaces draw (lumilio-ui/agent's IslandTraceBlock). Tool steps first, in
// the order they started, then results, the paused action, and the answer.
// The words come in a TraceCopy so the mapping stays a pure function.
import type { ApprovalState, IslandTraceBlock, TraceStatus } from "lumilio-ui/agent";
import { t } from "nsh/i18n";
import { tn } from "../../lib/i18n";
import type { ToolStep } from "./stream";
import type { Turn } from "./store";

/** The localized words the trace needs (web/'s useTraceCopy). */
export interface TraceCopy {
  toolRunning: string;
  toolDone: string;
  toolFailed: string;
  toolCancelled: string;
  emptyResult: string;
  answer: string;
  confirmLabel: string;
  /** The question a paused action asks, naming its object and count. */
  approvalMessage: (info: Record<string, unknown>) => string;
}

export function traceCopy(): TraceCopy {
  return {
    toolRunning: t("lumilio.tools.running"),
    toolDone: t("lumilio.tools.done"),
    toolFailed: t("lumilio.tools.failed"),
    toolCancelled: t("lumilio.tools.cancelled"),
    emptyResult: t("lumilio.tools.emptyResult"),
    answer: t("lumilio.island.answer"),
    confirmLabel: t("lumilio.chat.confirmation.confirm"),
    approvalMessage: (info) => confirmationMessage(info) || t("lumilio.chat.confirmation.title"),
  };
}

/** web/'s confirmationCopy: the question a paused action asks, naming its object and count. */
export function confirmationMessage(info: Record<string, unknown>): string {
  const action = info.action ?? info.Action;
  const count = info.count ?? info.Count;
  const title = (info.title ?? info.Title) as string | undefined;
  if (action === "save_music_playlist" && title && typeof count === "number")
    return info.playlist_id ? tn("music.agent.confirmAppend", count, { title }) : tn("music.agent.confirmCreate", count, { title });
  if (action === "create_album" && title && typeof count === "number") return tn("lumilio.chat.confirmation.createAlbum", count, { title });
  if (action === "add_to_album" && typeof count === "number") return tn("lumilio.chat.confirmation.addToAlbum", count);
  return String(info.message ?? info.Message ?? "");
}

const isEmptyResult = (tool: ToolStep) => tool.status === "success" && tool.refId !== undefined && tool.count === 0;

export function toolStatus(tool: ToolStep): TraceStatus {
  if (tool.status === "running") return "running";
  if (tool.status === "error") return "failed";
  if (tool.status === "cancelled") return "stopped";
  return isEmptyResult(tool) ? "warning" : "done";
}

/** What a tool step says in one line: its summary, or the plain word for its state. */
export function toolSummary(tool: ToolStep, copy: TraceCopy): string {
  if (isEmptyResult(tool)) return copy.emptyResult;
  if (tool.status === "cancelled") return copy.toolCancelled;
  const summary = tool.message ?? tool.error?.message;
  if (summary) return summary;
  if (tool.status === "running") return copy.toolRunning;
  if (tool.status === "error") return copy.toolFailed;
  return copy.toolDone;
}

const countMeta = (count: number | undefined) => (count !== undefined && count > 0 ? String(count) : undefined);

/** A tool step as the panel lists it: the summary is the row, the hint opens. */
export function panelStep(tool: ToolStep, copy: TraceCopy): IslandTraceBlock {
  return {
    id: `tool:${tool.executionId}`,
    kind: "tool",
    label: toolSummary(tool, copy),
    meta: countMeta(tool.count),
    status: toolStatus(tool),
    body: tool.error?.hint ?? "",
    params: tool.error?.code ? [{ key: "code", value: tool.error.code }] : undefined,
  };
}

/** The paused action's receipt, once the Server has one. */
export function approvalReceipt(turn: Turn) {
  const info = turn.confirm?.interrupt.info ?? {};
  const effectId = String(info.effect_id ?? info.EffectID ?? "");
  return turn.receipts.find((receipt) => (effectId ? receipt.effect_id === effectId : true));
}

/** The paused action's state as lumilio-ui/agent's ApprovalCard reads it (web/'s ConfirmationState). */
export function approvalState(turn: Turn): ApprovalState | null {
  const confirm = turn.confirm;
  if (!confirm) return null;
  if (confirm.state === "pending") return turn.status === "stopped" ? "cancelled" : "pending";
  if (confirm.state === "submitting") return confirm.approved ? "submitting_approval" : "submitting_rejection";
  const receipt = approvalReceipt(turn);
  if (receipt?.status === "failed") return "failed";
  if (receipt?.status === "cancelled") return "cancelled";
  if (receipt) return receipt.status === "committed" ? "committed" : "rejected";
  return confirm.approved ? "committed" : "rejected";
}

function approvalStatus(state: ApprovalState): TraceStatus {
  switch (state) {
    case "pending":
    case "failed":
      return "pending";
    case "submitting_approval":
    case "submitting_rejection":
      return "running";
    case "committed":
      return "committed";
    case "rejected":
      return "rejected";
    case "cancelled":
      return "stopped";
  }
}

/** The turn did what was asked: it ran to its end and nothing in it was refused. */
export const turnSucceeded = (turn: Turn | null) => turn?.status === "completed" && !turn.error && turn.confirm?.approved !== false;

export const ANSWER_ID = "answer";
export const ERROR_ID = "error";
export const widgetTraceId = (refId: string) => `widget:${refId}`;

/** The island's trace of one turn: every part becomes a step. */
export function islandTrace(turn: Turn | null, copy: TraceCopy): IslandTraceBlock[] {
  if (!turn) return [];
  const blocks: IslandTraceBlock[] = turn.tools.map((tool) => ({
    id: `tool:${tool.executionId}`,
    kind: "tool",
    label: tool.name,
    meta: countMeta(tool.count),
    status: toolStatus(tool),
    body: toolSummary(tool, copy),
    params: tool.error?.hint ? [{ key: "hint", value: tool.error.hint }] : undefined,
  }));
  for (const widget of turn.widgets)
    blocks.push({ id: widgetTraceId(widget.refId), kind: "result", label: widget.title || widget.widget, meta: countMeta(widget.count), status: "done", body: widget.title ?? "" });
  const state = approvalState(turn);
  if (turn.confirm && state) {
    const question = copy.approvalMessage(turn.confirm.interrupt.info);
    blocks.push({
      id: turn.confirm.interrupt.id,
      kind: "approval",
      label: copy.confirmLabel,
      status: approvalStatus(state),
      body: approvalReceipt(turn)?.message ?? question,
      approval: { title: question, detail: "", confirmLabel: copy.confirmLabel },
    });
  }
  if (turn.text) blocks.push({ id: ANSWER_ID, kind: "answer", label: copy.answer, status: turn.status === "stopped" ? "stopped" : "done", body: turn.text });
  if (turn.error) blocks.push({ id: ERROR_ID, kind: "answer", label: copy.answer, status: "failed", body: turn.error });
  return blocks;
}

/** The step the island's pill names while the agent works. */
export function runningStep(trace: IslandTraceBlock[], turn: Turn | null, copy: TraceCopy): IslandTraceBlock | null {
  const current = trace[trace.length - 1];
  if (!current) return null;
  const tool = turn?.tools.find((step) => `tool:${step.executionId}` === current.id);
  return tool ? { ...current, label: toolSummary(tool, copy), meta: undefined } : { ...current, meta: undefined };
}
