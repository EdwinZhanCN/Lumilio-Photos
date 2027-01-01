import type { FileLike } from "../types";
import type { BlockedReason } from "./blocked";
import { completionFraction, emptySummary, type JobSummary } from "./job-summary";
import { createMeter, elapsedMs, pauseMeter, recordSample, resumeMeter, type TransferMeter } from "./transfer-meter";

/**
 * queued: waits for the job before it. running, paused, stopping: the one job
 * being sent. finished: done, stopped, or partly failed; stays as the record.
 * blocked: could not start (the Server unreachable, or the Repository will
 * not take uploads).
 */
export type JobPhase = "queued" | "running" | "paused" | "stopping" | "finished" | "blocked";

/** A file that failed, kept so Retry can send it again. */
export interface FailedFile<F extends FileLike = FileLike> {
  name: string;
  error: string;
  file: F;
}

export interface UploadJob<F extends FileLike = FileLike> {
  id: string;
  /** Destination Repository id and its display name when known. */
  repositoryId?: string;
  repositoryName?: string;
  files: F[];
  phase: JobPhase;
  blockedReason?: BlockedReason;
  /** The person stopped it before it ended. */
  stopped: boolean;
  summary: JobSummary;
  meter: TransferMeter;
  /** Files that failed, kept so Retry can send them again. */
  failed: FailedFile<F>[];
  /** Transfer time in milliseconds, set when the job finishes. */
  elapsedMs: number;
}

export type JobsAction<F extends FileLike = FileLike> =
  | { type: "enqueue"; job: UploadJob<F> }
  | { type: "start"; id: string; now: number }
  | { type: "progress"; id: string; summary: JobSummary; now: number }
  | { type: "pause"; id: string; now: number }
  | { type: "resume"; id: string; now: number }
  | { type: "stopping"; id: string; now: number }
  | { type: "finish"; id: string; now: number; failed: FailedFile<F>[]; summary: JobSummary; stopped: boolean }
  | { type: "dismiss"; id: string };

export function createJob<F extends FileLike>(input: { id: string; files: F[]; repositoryId?: string; repositoryName?: string; blockedReason?: BlockedReason }): UploadJob<F> {
  return {
    id: input.id,
    repositoryId: input.repositoryId,
    repositoryName: input.repositoryName,
    files: input.files,
    phase: input.blockedReason ? "blocked" : "queued",
    blockedReason: input.blockedReason,
    stopped: false,
    summary: emptySummary(input.files),
    meter: createMeter(),
    failed: [],
    elapsedMs: 0,
  };
}

/** Jobs that occupy the one sending slot. */
export const isActivePhase = (phase: JobPhase): boolean => phase === "running" || phase === "paused" || phase === "stopping";

/** What is left to send as one bar: how much of the jobs not ended yet is done, 0 to 1; null with none. */
export function overallProgress<F extends FileLike>(jobs: readonly UploadJob<F>[]): { value: number; paused: boolean } | null {
  const open = jobs.filter((job) => job.phase === "queued" || isActivePhase(job.phase));
  if (open.length === 0) return null;
  const bytes = open.reduce((sum, job) => sum + job.summary.totalBytes, 0);
  const share = (job: UploadJob<F>) => (bytes > 0 ? job.summary.totalBytes / bytes : 1 / open.length);
  return { value: open.reduce((sum, job) => sum + completionFraction(job.summary) * share(job), 0), paused: open.some((job) => job.phase === "paused") };
}

/** The job to run next: the first queued one, while no job is being sent. */
export function nextQueued<F extends FileLike>(jobs: readonly UploadJob<F>[]): UploadJob<F> | undefined {
  if (jobs.some((job) => isActivePhase(job.phase))) return undefined;
  return jobs.find((job) => job.phase === "queued");
}

const update = <F extends FileLike>(jobs: UploadJob<F>[], id: string, change: (job: UploadJob<F>) => UploadJob<F>): UploadJob<F>[] => {
  let changed = false;
  const next = jobs.map((job) => {
    if (job.id !== id) return job;
    const result = change(job);
    if (result !== job) changed = true;
    return result;
  });
  return changed ? next : jobs;
};

const readingOf = (summary: JobSummary, now: number) => ({ now, sentBytes: summary.sentBytes, fraction: completionFraction(summary) });

/** One step of the tray's jobs; returns the same array when nothing changed. */
export function jobsReducer<F extends FileLike>(jobs: UploadJob<F>[], action: JobsAction<F>): UploadJob<F>[] {
  switch (action.type) {
    case "enqueue":
      return [...jobs, action.job];
    case "start":
      return update(jobs, action.id, (job) => (job.phase === "queued" ? { ...job, phase: "running", meter: recordSample(job.meter, readingOf(job.summary, action.now)) } : job));
    case "progress":
      return update(jobs, action.id, (job) => (isActivePhase(job.phase) ? { ...job, summary: action.summary, meter: recordSample(job.meter, readingOf(action.summary, action.now)) } : job));
    case "pause":
      return update(jobs, action.id, (job) => (job.phase === "running" ? { ...job, phase: "paused", meter: pauseMeter(job.meter, action.now) } : job));
    case "resume":
      return update(jobs, action.id, (job) => (job.phase === "paused" ? { ...job, phase: "running", meter: resumeMeter(job.meter, action.now) } : job));
    case "stopping":
      return update(jobs, action.id, (job) => (job.phase === "running" || job.phase === "paused" ? { ...job, phase: "stopping", meter: resumeMeter(job.meter, action.now) } : job));
    case "finish":
      return update(jobs, action.id, (job) => ({
        ...job,
        phase: "finished",
        stopped: action.stopped,
        summary: action.summary,
        failed: action.failed,
        meter: recordSample(job.meter, readingOf(action.summary, action.now)),
        elapsedMs: elapsedMs(job.meter, action.now),
      }));
    case "dismiss":
      return jobs.filter((job) => job.id !== action.id);
    default:
      return jobs;
  }
}
