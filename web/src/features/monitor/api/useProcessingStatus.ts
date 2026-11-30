import { $api } from "@/lib/http-commons/queryClient";
import { useAuth } from "@/features/auth";
import { processingFacts, processingTone } from "../model/processingStatus";

export type ProcessingSummaryState = "idle" | "busy" | "attention" | "unknown";

export interface ProcessingSummaryLine {
  state: ProcessingSummaryState;
  /** Files and Catalog updates waiting or in progress. */
  waiting: number;
  /** Files and Catalog updates that failed. */
  failed: number;
}

const UNKNOWN: ProcessingSummaryLine = { state: "unknown", waiting: 0, failed: 0 };

/**
 * One summarised processing state for the sidebar status line. It shares the
 * Processing page's snapshot query (same key, same five-second poll). Only administrators can read the
 * snapshot, so everyone else is "unknown" without a request. A failed read is
 * "unknown" too, never a guess.
 */
export function useProcessingStatusLine(): ProcessingSummaryLine {
  const { user } = useAuth();
  const query = $api.useQuery(
    "get",
    "/api/v1/admin/processing",
    {},
    {
      enabled: user?.role === "admin",
      staleTime: 5000,
      refetchInterval: 5000,
      refetchIntervalInBackground: true,
      retry: false,
    },
  );
  if (user?.role !== "admin" || query.isError || !query.data) return UNKNOWN;
  const facts = processingFacts(query.data);
  const tone = processingTone(facts);
  return {
    state: tone === "ok" ? "idle" : tone,
    waiting: facts.waitingFiles + facts.waitingUpdates,
    failed: facts.failedFiles + facts.failedUpdates,
  };
}
