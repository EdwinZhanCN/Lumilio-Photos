import { $api } from "@/lib/http-commons/queryClient";

/**
 * The shape `@/features/monitor` publishes as `useProcessingSummary()` for the
 * sidebar status line. Kept here so the shell compiles whether or not the
 * monitor feature exports it yet.
 */
export interface ProcessingState {
  state: "idle" | "busy" | "attention" | "unknown";
  waiting: number;
  failed: number;
}

const UNKNOWN: ProcessingState = { state: "unknown", waiting: 0, failed: 0 };

// The monitor feature's public entry is resolved at build time: while it has no
// `useProcessingSummary` export the line stays silent instead of breaking the app.
const monitorModules = import.meta.glob<{ useProcessingSummary?: () => ProcessingState }>(
  "../../features/monitor/index.ts",
  { eager: true },
);
const monitorHook = Object.values(monitorModules)[0]?.useProcessingSummary;

/** Processing totals for the status line. Admin only: the endpoint is an administration read. */
export const useProcessingState: () => ProcessingState = monitorHook ?? (() => UNKNOWN);

/** Whether the processing signal is wired to the monitor feature. */
export const processingStateAvailable = Boolean(monitorHook);

export type Reachability = "reachable" | "unreachable" | "unknown";

/**
 * Whether the Server answers. Reads the same query `HealthPoller` keeps fresh,
 * so there is one health request and "not asked yet" is not shown as down.
 */
export function useReachability(): Reachability {
  const query = $api.useQuery(
    "get",
    "/api/v1/health",
    {},
    { retry: false, staleTime: 10_000, refetchOnMount: false, refetchOnWindowFocus: false },
  );
  if (query.isError) return "unreachable";
  if (query.isSuccess) return "reachable";
  return "unknown";
}

export type SystemStatus =
  | { kind: "upToDate"; tone: "idle" }
  | { kind: "processing"; tone: "busy"; count: number }
  | { kind: "needsAttention"; tone: "attention"; count: number }
  | { kind: "unreachable"; tone: "attention" };

/** One state for the line, or null when nothing true can be said yet. */
export function resolveSystemStatus(
  reachability: Reachability,
  processing: ProcessingState,
): SystemStatus | null {
  if (reachability === "unreachable") return { kind: "unreachable", tone: "attention" };
  switch (processing.state) {
    case "attention":
      return { kind: "needsAttention", tone: "attention", count: processing.failed };
    case "busy":
      return { kind: "processing", tone: "busy", count: processing.waiting };
    case "idle":
      return { kind: "upToDate", tone: "idle" };
    default:
      return null;
  }
}
