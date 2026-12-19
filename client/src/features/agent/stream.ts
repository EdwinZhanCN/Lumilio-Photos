// web/'s agentStream: the Agent's SSE endpoints read through the session's
// authenticated fetch, its response body streamed and split into events.
// Each event type goes to its callback; the stream resolves when it closes.
import { session, api } from "../../lib/session";

export type RunStatus = "running" | "cancel_requested" | "awaiting_confirmation" | "cancelled" | "completed" | "failed";

export interface EffectReceipt {
  effect_id: string;
  tool_name: string;
  status: "committed" | "rejected" | "cancelled" | "failed";
  count: number;
  message: string;
  album_id?: number;
  playlist_id?: string;
}

/** One tool execution (web/'s ToolBlock), upserted by `executionId` as side events arrive. */
export interface ToolStep {
  executionId: string;
  name: string;
  status: "running" | "success" | "error" | "cancelled";
  message?: string;
  error?: { code: string; message: string; hint?: string };
  refId?: string;
  count?: number;
}

/** A result shown in the turn (web/'s widget_show). */
export interface Widget {
  refId: string;
  widget: string;
  title?: string;
  count?: number;
}

export interface Interrupt {
  id: string;
  info: Record<string, unknown>;
}

export interface StreamCallbacks {
  onUsage?: (tokens: { promptTokens: number; completionTokens: number }) => void;
  onSession: (threadId: string, runId: string, dropped: { id: string; type: string }[]) => void;
  onRunStatus: (runId: string, status: RunStatus) => void;
  onChunk: (output: string) => void;
  onInterrupt: (interrupt: Interrupt) => void;
  onReceipt: (receipt: EffectReceipt) => void;
  /** A result to show in the turn (web/'s widget_show): assets or a music selection. */
  onWidget: (widget: Widget) => void;
  /** A tool step started, progressed or settled (web/'s tool_execution). */
  onTool: (tool: ToolStep) => void;
  onError: (problem: unknown) => void;
  onDone: () => void;
}

/** Splits an SSE byte stream into `{ event, data }` messages (the WHATWG rules web/'s fetch-event-source follows). */
export function sseParser(onMessage: (event: string, data: string) => void) {
  let buffer = "";
  let event = "";
  let data: string[] = [];
  const dispatch = () => {
    if (data.length > 0 || event) onMessage(event || "message", data.join("\n"));
    event = "";
    data = [];
  };
  return {
    push(text: string) {
      buffer += text;
      let index: number;
      while ((index = buffer.search(/\r\n|\n|\r/)) >= 0) {
        const line = buffer.slice(0, index);
        buffer = buffer.slice(index + (buffer.startsWith("\r\n", index) ? 2 : 1));
        if (line === "") dispatch();
        else if (line.startsWith(":")) continue;
        else {
          const colon = line.indexOf(":");
          const field = colon < 0 ? line : line.slice(0, colon);
          const value = colon < 0 ? "" : line.slice(colon + 1).replace(/^ /, "");
          if (field === "event") event = value;
          else if (field === "data") data.push(value);
        }
      }
    },
    end() {
      if (buffer) this.push("\n");
      dispatch();
    },
  };
}

function interruptOf(value: unknown): Interrupt | null {
  const info = value as { InterruptContexts?: { ID: string; Info?: Record<string, unknown>; IsRootCause?: boolean }[] } | undefined;
  const contexts = info?.InterruptContexts;
  if (!Array.isArray(contexts) || contexts.length === 0) return null;
  const root = contexts.find((context) => context.IsRootCause) ?? contexts[0]!;
  return { id: root.ID, info: root.Info ?? {} };
}

const parse = (data: string): unknown => {
  try {
    return data ? JSON.parse(data) : undefined;
  } catch {
    return undefined;
  }
};

export async function streamAgent(path: "/api/v1/agent/chat" | "/api/v1/agent/chat/resume", body: unknown, callbacks: StreamCallbacks, signal: AbortSignal): Promise<void> {
  const response = await session.request(path, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(body), signal });
  if (!response.ok) {
    callbacks.onError(await response.json().catch(() => undefined));
    return;
  }
  const parser = sseParser((event, data) => {
    const payload = parse(data) as Record<string, unknown> | undefined;
    switch (event) {
      case "session_info":
        if (payload?.thread_id && payload.run_id) {
          const dropped = Array.isArray(payload.dropped_mentions) ? (payload.dropped_mentions as { id: string; type: string }[]) : [];
          callbacks.onSession(String(payload.thread_id), String(payload.run_id), dropped);
        }
        break;
      case "run_status":
        if (payload?.run_id && typeof payload.status === "string") callbacks.onRunStatus(String(payload.run_id), payload.status as RunStatus);
        break;
      case "message":
      case "action": {
        if (typeof payload?.output === "string" && payload.output) callbacks.onChunk(payload.output);
        const action = payload?.action as { interrupted?: unknown; Interrupted?: unknown } | undefined;
        const interrupt = interruptOf(action?.interrupted ?? action?.Interrupted);
        if (interrupt) callbacks.onInterrupt(interrupt);
        break;
      }
      case "side_event": {
        const side = payload as
          | {
              type?: string;
              usage?: { promptTokens: number; completionTokens: number };
              receipt?: EffectReceipt;
              tool?: { name?: string; executionId?: string };
              execution?: { status?: ToolStep["status"]; message?: string; error?: ToolStep["error"] };
              data?: { refId?: string; widget?: string; count?: number; params?: { title?: string } };
            }
          | undefined;
        if (side?.type === "token_usage" && side.usage) callbacks.onUsage?.(side.usage);
        if (side?.type === "effect_receipt" && side.receipt) callbacks.onReceipt(side.receipt);
        if (side?.type === "widget_show" && side.data?.refId)
          callbacks.onWidget({ refId: side.data.refId, widget: side.data.widget ?? "asset_grid", title: side.data.params?.title, count: side.data.count });
        if (side?.type === "tool_execution" && side.tool?.executionId)
          callbacks.onTool({
            executionId: side.tool.executionId,
            name: side.tool.name ?? "",
            status: side.execution?.status ?? "running",
            message: side.execution?.message,
            error: side.execution?.error,
            refId: side.data?.refId,
            count: side.data?.count,
          });
        break;
      }
      case "error":
        callbacks.onError(payload);
        break;
      case "done":
        callbacks.onDone();
        break;
      default:
        break; // heartbeats and later events
    }
  });
  const reader = response.body?.getReader();
  if (!reader) {
    parser.push(await response.text());
    parser.end();
    return;
  }
  const decoder = new TextDecoder();
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    parser.push(decoder.decode(value, { stream: true }));
  }
  parser.end();
}

export async function cancelRun(threadId: string, runId: string): Promise<{ status: string }> {
  const { data, error, response } = await api.POST("/api/v1/agent/chat/cancel", { body: { thread_id: threadId, run_id: runId } });
  if (!response.ok || !data) throw error;
  return data as { status: string };
}

/** web/'s getAgentEffectStatus: a confirmation's receipt after its stream ended. */
export async function effectStatus(threadId: string, effectId: string): Promise<{ status: string; receipt?: EffectReceipt } | null> {
  const { data } = await api.GET("/api/v1/agent/effects/{id}", { params: { path: { id: effectId }, query: { thread_id: threadId } } } as never);
  return (data as { status: string; receipt?: EffectReceipt } | undefined) ?? null;
}
