import type { IslandTraceBlock, TraceStatus } from "@lumilio/ui";
import type { ChatMessage, ConfirmBlock, ConfirmationState, ToolBlock } from "./chatTypes";

/** The localized words the trace needs; the mapping itself stays pure. */
export interface TraceCopy {
  toolRunning: string;
  toolDone: string;
  toolFailed: string;
  toolCancelled: string;
  emptyResult: string;
  answer: string;
  note: string;
  confirmLabel: string;
  /** The question a paused action asks, as the confirmation card words it. */
  approvalMessage: (block: ConfirmBlock) => string;
  failed: string;
}

const isEmptyResult = (block: ToolBlock) =>
  block.status === "success" && block.refId !== undefined && block.count === 0;

export function toolStatus(block: ToolBlock): TraceStatus {
  if (block.status === "running") return "running";
  if (block.status === "error") return "failed";
  if (block.status === "cancelled") return "stopped";
  return isEmptyResult(block) ? "warning" : "done";
}

/** What a tool step says in one line: its summary, or the plain word for its state. */
export function toolSummary(block: ToolBlock, copy: TraceCopy): string {
  if (isEmptyResult(block)) return copy.emptyResult;
  if (block.status === "cancelled") return copy.toolCancelled;
  const summary = block.message ?? block.error?.message;
  if (summary) return summary;
  if (block.status === "running") return copy.toolRunning;
  if (block.status === "error") return copy.toolFailed;
  return copy.toolDone;
}

const countMeta = (count: number | undefined) =>
  count !== undefined && count > 0 ? String(count) : undefined;

/** A tool step as the panel lists it: the summary is the row, the hint opens. */
export function panelStep(block: ToolBlock, copy: TraceCopy): IslandTraceBlock {
  return {
    id: block.id,
    kind: "tool",
    label: toolSummary(block, copy),
    meta: countMeta(block.count),
    status: toolStatus(block),
    body: block.error?.hint ?? "",
    params: block.error?.code ? [{ key: "code", value: block.error.code }] : undefined,
  };
}

export function confirmStatus(state: ConfirmationState): TraceStatus {
  switch (state) {
    case "pending":
    case "failed":
      // A failed confirmation is answered again, safely: it still waits.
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

/** The approval's trace id is its interrupt id, so a decision routes straight back. */
export function confirmationTraceId(block: ConfirmBlock): string | null {
  return block.interrupt.InterruptContexts.find((context) => context.IsRootCause)?.ID ?? null;
}

/**
 * The island's trace of one assistant turn: every block becomes a step. Text
 * before the last block is the assistant thinking aloud; the final text is
 * the answer.
 */
export function islandTrace(message: ChatMessage | undefined, copy: TraceCopy): IslandTraceBlock[] {
  if (!message || message.role !== "assistant") return [];
  const last = message.blocks.length - 1;
  return message.blocks.flatMap((block, index): IslandTraceBlock[] => {
    switch (block.kind) {
      case "text": {
        const answer = index === last;
        return [
          {
            id: block.id,
            kind: answer ? "answer" : "think",
            label: answer ? copy.answer : copy.note,
            status: message.status === "stopped" && answer ? "stopped" : "done",
            body: block.markdown,
          },
        ];
      }
      case "tool":
        return [
          {
            id: block.id,
            kind: "tool",
            label: block.name,
            meta: countMeta(block.count),
            status: toolStatus(block),
            body: toolSummary(block, copy),
            params: block.error?.hint ? [{ key: "hint", value: block.error.hint }] : undefined,
          },
        ];
      case "widget":
        return [
          {
            id: block.id,
            kind: "result",
            label: block.title || block.widget,
            meta: countMeta(block.count),
            status: "done",
            body: block.title ?? "",
          },
        ];
      case "confirm": {
        const id = confirmationTraceId(block);
        if (!id) return [];
        const question = copy.approvalMessage(block);
        return [
          {
            id,
            kind: "approval",
            label: copy.confirmLabel,
            status: confirmStatus(block.state),
            body: block.receipt?.message ?? question,
            approval: { title: question, detail: "", confirmLabel: copy.confirmLabel },
          },
        ];
      }
    }
  });
}

/** The step the island's pill names while the assistant works. */
export function runningStep(
  trace: IslandTraceBlock[],
  message: ChatMessage | undefined,
  copy: TraceCopy,
): IslandTraceBlock | null {
  const current = trace[trace.length - 1];
  if (!current) return null;
  const tool = message?.blocks.find((block) => block.id === current.id);
  if (tool?.kind === "tool") {
    return { ...current, label: toolSummary(tool, copy), meta: undefined };
  }
  return { ...current, meta: undefined };
}
