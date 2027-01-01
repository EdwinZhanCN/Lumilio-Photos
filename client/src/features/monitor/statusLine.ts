// web/'s useProcessingStatusLine: the processing totals for the sidebar's
// status line, read every 5 s for an administrator (the endpoint is an
// administration read). Anything unread is "unknown".
import { signal } from "nsh";
import { repeat } from "../../lib/repeat";
import { api } from "../../lib/session";
import { processingFacts, processingTone, type ProcessingSummary } from "./processing";

export interface ProcessingState {
  state: "idle" | "busy" | "attention" | "unknown";
  waiting: number;
  failed: number;
}
const UNKNOWN: ProcessingState = { state: "unknown", waiting: 0, failed: 0 };
export const processingState = signal<ProcessingState>(UNKNOWN);

export function pollProcessing(): () => void {
  const stop = repeat(
    () => 5000,
    async () => {
      try {
        const { data } = await api.GET("/api/v1/admin/processing", {});
        if (!data) processingState.set(UNKNOWN);
        else {
          const facts = processingFacts(data as ProcessingSummary);
          const tone = processingTone(facts);
          processingState.set({ state: tone === "ok" ? "idle" : tone, waiting: facts.waitingFiles + facts.waitingUpdates, failed: facts.failedFiles + facts.failedUpdates });
        }
      } catch {
        processingState.set(UNKNOWN);
      }
    },
  );
  return () => {
    stop();
    processingState.set(UNKNOWN);
  };
}
