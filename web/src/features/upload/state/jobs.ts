import { completionFraction, emptySummary, type JobSummary } from "../model/job-summary.ts";
import {
  createMeter,
  elapsedMs,
  pauseMeter,
  recordSample,
  resumeMeter,
  type TransferMeter,
} from "../model/transfer-meter.ts";
import type { BlockedReason } from "../model/blocked.ts";
import type { FailedFile } from "../modules/process/types.ts";

/**
 * queued: waits for the job before it. running, paused, stopping: the one job
 * being sent. finished: done, stopped, or partly failed; stays as the record.
 * blocked: could not start (offline, or the Repository will not take uploads).
 */
export type JobPhase = "queued" | "running" | "paused" | "stopping" | "finished" | "blocked";

export interface UploadJob {
  id: string;
  /** Destination Repository id and its display name when known. */
  repositoryId?: string;
  repositoryName?: string;
  files: File[];
  phase: JobPhase;
  blockedReason?: BlockedReason;
  /** The person stopped it before it ended. */
  stopped: boolean;
  summary: JobSummary;
  meter: TransferMeter;
  /** Files that failed, kept so Retry can send them again. */
  failed: FailedFile[];
  /** Transfer time in milliseconds, set when the job finishes. */
  elapsedMs: number;
}

export type JobsAction =
  | { type: "enqueue"; job: UploadJob }
  | { type: "start"; id: string; now: number }
  | { type: "progress"; id: string; summary: JobSummary; now: number }
  | { type: "pause"; id: string; now: number }
  | { type: "resume"; id: string; now: number }
  | { type: "stopping"; id: string; now: number }
  | {
      type: "finish";
      id: string;
      now: number;
      failed: FailedFile[];
      summary: JobSummary;
      stopped: boolean;
    }
  | { type: "dismiss"; id: string };

export function createJob(input: {
  id: string;
  files: File[];
  repositoryId?: string;
  repositoryName?: string;
  blockedReason?: BlockedReason;
}): UploadJob {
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
export const isActivePhase = (phase: JobPhase): boolean =>
  phase === "running" || phase === "paused" || phase === "stopping";

const update = (
  jobs: UploadJob[],
  id: string,
  change: (job: UploadJob) => UploadJob,
): UploadJob[] => {
  let changed = false;
  const next = jobs.map((job) => {
    if (job.id !== id) return job;
    const result = change(job);
    if (result !== job) changed = true;
    return result;
  });
  return changed ? next : jobs;
};

export function jobsReducer(jobs: UploadJob[], action: JobsAction): UploadJob[] {
  switch (action.type) {
    case "enqueue":
      return [...jobs, action.job];

    case "start":
      return update(jobs, action.id, (job) =>
        job.phase === "queued"
          ? {
              ...job,
              phase: "running",
              meter: recordSample(job.meter, readingOf(job.summary, action.now)),
            }
          : job,
      );

    case "progress":
      return update(jobs, action.id, (job) => {
        if (!isActivePhase(job.phase)) return job;
        return {
          ...job,
          summary: action.summary,
          meter: recordSample(job.meter, readingOf(action.summary, action.now)),
        };
      });

    case "pause":
      return update(jobs, action.id, (job) =>
        job.phase === "running"
          ? { ...job, phase: "paused", meter: pauseMeter(job.meter, action.now) }
          : job,
      );

    case "resume":
      return update(jobs, action.id, (job) =>
        job.phase === "paused"
          ? { ...job, phase: "running", meter: resumeMeter(job.meter, action.now) }
          : job,
      );

    case "stopping":
      return update(jobs, action.id, (job) =>
        job.phase === "running" || job.phase === "paused"
          ? { ...job, phase: "stopping", meter: resumeMeter(job.meter, action.now) }
          : job,
      );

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

function readingOf(summary: JobSummary, now: number) {
  return { now, sentBytes: summary.sentBytes, fraction: completionFraction(summary) };
}
