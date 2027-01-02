// web/'s useProcessingStatusLine: the processing totals for the sidebar's
// status line, read every 5 s. An administrator sees the whole Server's work;
// anyone else how their own files stand, which is all the Server tells them.
// Anything unread is "unknown". The same answers say when the Server's work
// changed the library: a scan, an import, an upload from another device.
import { signal } from "nsh";
import { repeat } from "../../lib/repeat";
import { libraryChanged } from "../../lib/libraryVersion";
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

/** What one answer says: the line's state, and what tells whether the library changed. */
interface Reading {
  line: ProcessingState;
  working: boolean;
  /** Differs once the Server added an asset or finished any work; only an administrator is told. */
  mark?: string;
}

async function everyone(): Promise<Reading | null> {
  const { data } = await api.GET("/api/v1/admin/processing", {});
  if (!data) return null;
  const facts = processingFacts(data as ProcessingSummary);
  const overview = (data as ProcessingSummary).overview;
  const tone = processingTone(facts);
  const waiting = facts.waitingFiles + facts.waitingUpdates;
  const failed = facts.failedFiles + facts.failedUpdates;
  return {
    // Files that wait for Lumi are said once nothing else is being done.
    line: failed === 0 && waiting > 0 ? { state: "busy", waiting, failed } : { state: tone === "ok" ? "idle" : tone, waiting, failed, awaitingLumi: facts.awaitingLumi },
    working: waiting + facts.running > 0,
    mark: `${overview?.media_total} ${overview?.last_activity_at}`,
  };
}

async function own(): Promise<Reading | null> {
  const { data } = await api.GET("/api/v1/processing", {});
  return data ? { line: data, working: data.waiting > 0 } : null;
}

/** While the Server works, the library is read again at most this often. */
const WHILE_WORKING_MS = 30_000;

/**
 * Tells the app that the library changed: when the Server's work is done and,
 * for an administrator, while it goes on, since it also names places, people
 * and events. Anyone else is told of their own files alone: another member's
 * shared photographs show after the next change or visit.
 */
function followLibrary(): (now: Reading) => void {
  let last: Reading | null = null;
  let told = -Infinity;
  return (now) => {
    const done = last?.working && !now.working;
    if (last && (done || now.mark !== last.mark)) {
      // The next answers still differ from `last`, so none is missed.
      if (now.working && Date.now() - told < WHILE_WORKING_MS) return;
      told = Date.now();
      libraryChanged();
    }
    last = now;
  };
}

export function pollProcessing(isAdmin: boolean): () => void {
  let stopped = false;
  const follow = followLibrary();
  const stop = repeat(
    () => 5000,
    async () => {
      const reading = await (isAdmin ? everyone() : own()).catch(() => null);
      if (stopped) return;
      processingState.set(reading?.line ?? UNKNOWN);
      if (reading) follow(reading);
    },
  );
  return () => {
    stopped = true;
    stop();
    processingState.set(UNKNOWN);
  };
}
