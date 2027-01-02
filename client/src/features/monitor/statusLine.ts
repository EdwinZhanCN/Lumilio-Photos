// web/'s useProcessingStatusLine: the processing totals for the sidebar's
// status line, read every 5 s. An administrator sees the whole Server's work;
// anyone else how their own files stand, which is all the Server tells them.
// Anything unread is "unknown".
import { signal } from "nsh";
import { repeat } from "../../lib/repeat";
import { api } from "../../lib/session";
import { processingFacts, processingTone, type ProcessingSummary } from "./processing";

export interface ProcessingState {
  state: "idle" | "busy" | "attention" | "unknown";
  waiting: number;
  failed: number;
  /** Files that only wait for a Lumi node: an administrator's to know. */
  awaitingLumi?: number;
}
const UNKNOWN: ProcessingState = { state: "unknown", waiting: 0, failed: 0 };
export const processingState = signal<ProcessingState>(UNKNOWN);

async function everyone(): Promise<ProcessingState> {
  const { data } = await api.GET("/api/v1/admin/processing", {});
  if (!data) return UNKNOWN;
  const facts = processingFacts(data as ProcessingSummary);
  const tone = processingTone(facts);
  const waiting = facts.waitingFiles + facts.waitingUpdates;
  const failed = facts.failedFiles + facts.failedUpdates;
  // Files that wait for Lumi are said once nothing else is being done.
  if (failed === 0 && waiting > 0) return { state: "busy", waiting, failed };
  return { state: tone === "ok" ? "idle" : tone, waiting, failed, awaitingLumi: facts.awaitingLumi };
}

const own = async (): Promise<ProcessingState> => (await api.GET("/api/v1/processing", {})).data ?? UNKNOWN;

export function pollProcessing(isAdmin: boolean): () => void {
  let stopped = false;
  const stop = repeat(
    () => 5000,
    async () => {
      const state = await (isAdmin ? everyone() : own()).catch(() => UNKNOWN);
      if (!stopped) processingState.set(state);
    },
  );
  return () => {
    stopped = true;
    stop();
    processingState.set(UNKNOWN);
  };
}
