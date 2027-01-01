// web/'s useProcessingStatusLine: the processing totals for the sidebar's
// status line, read every 5 s. An administrator sees the whole Server's work;
// anyone else how their own files stand, which is all the Server tells them.
// Anything unread is "unknown".
import { signal } from "nsh";
import { api } from "../../lib/session";
import { processingFacts, processingTone, type ProcessingSummary } from "./processing";

export interface ProcessingState {
  state: "idle" | "busy" | "attention" | "unknown";
  waiting: number;
  failed: number;
}
const UNKNOWN: ProcessingState = { state: "unknown", waiting: 0, failed: 0 };
export const processingState = signal<ProcessingState>(UNKNOWN);

async function everyone(): Promise<ProcessingState> {
  const { data } = await api.GET("/api/v1/admin/processing", {});
  if (!data) return UNKNOWN;
  const facts = processingFacts(data as ProcessingSummary);
  const tone = processingTone(facts);
  return { state: tone === "ok" ? "idle" : tone, waiting: facts.waitingFiles + facts.waitingUpdates, failed: facts.failedFiles + facts.failedUpdates };
}

const own = async (): Promise<ProcessingState> => (await api.GET("/api/v1/processing", {})).data ?? UNKNOWN;

export function pollProcessing(isAdmin: boolean): () => void {
  let stopped = false;
  let timer: ReturnType<typeof setTimeout> | undefined;
  const tick = async () => {
    try {
      const state = await (isAdmin ? everyone() : own());
      if (!stopped) processingState.set(state);
    } catch {
      if (!stopped) processingState.set(UNKNOWN);
    }
    if (!stopped) timer = setTimeout(() => void tick(), 5000);
  };
  void tick();
  return () => {
    stopped = true;
    if (timer !== undefined) clearTimeout(timer);
    processingState.set(UNKNOWN);
  };
}
