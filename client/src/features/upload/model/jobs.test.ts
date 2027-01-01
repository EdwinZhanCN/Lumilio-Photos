import { describe, expect, test as it } from "nsh/test";
import type { FileLike } from "../types";
import { emptySummary } from "./job-summary";
import { createJob, isActivePhase, jobsReducer, nextQueued, overallProgress, type JobsAction, type UploadJob } from "./jobs";

const file = (name: string, size = 10): FileLike => ({ name, size, type: "image/jpeg" });

const run = (...actions: JobsAction[]) => actions.reduce<UploadJob[]>((jobs, action) => jobsReducer(jobs, action), []);

const job = (id = "a", files = [file("a.jpg")]) => createJob({ id, files });

describe("jobsReducer", () => {
  it("queues a job, or blocks one that cannot start", () => {
    expect(job().phase).toBe("queued");
    const blocked = createJob({ id: "b", files: [file("b.jpg")], blockedReason: "offline" });
    expect(blocked.phase).toBe("blocked");
    expect(isActivePhase(blocked.phase)).toBe(false);
  });

  it("moves through start, pause, resume, and finish, leaving the pause out of the time", () => {
    const jobs = run({ type: "enqueue", job: job() }, { type: "start", id: "a", now: 0 }, { type: "pause", id: "a", now: 1000 });
    expect(jobs[0]?.phase).toBe("paused");
    const resumed = jobsReducer(jobs, { type: "resume", id: "a", now: 5000 });
    expect(resumed[0]?.phase).toBe("running");
    expect(resumed[0]?.meter.pausedMs).toBe(4000);

    const finished = jobsReducer(resumed, { type: "finish", id: "a", now: 6000, failed: [], summary: emptySummary([]), stopped: false });
    expect(finished[0]?.phase).toBe("finished");
    expect(finished[0]?.elapsedMs).toBe(2000);
  });

  it("ignores progress for a job that is not being sent", () => {
    const jobs = run({ type: "enqueue", job: job() });
    const next = jobsReducer(jobs, { type: "progress", id: "a", summary: emptySummary([file("x")]), now: 10 });
    expect(next).toBe(jobs);
  });

  it("takes no samples while paused", () => {
    const paused = run({ type: "enqueue", job: job() }, { type: "start", id: "a", now: 0 }, { type: "pause", id: "a", now: 100 });
    const sent = { ...emptySummary([file("a.jpg", 1000)]), sentBytes: 500 };
    const next = jobsReducer(paused, { type: "progress", id: "a", summary: sent, now: 2000 });
    expect(next[0]?.summary.sentBytes).toBe(500);
    expect(next[0]?.meter.samples).toBe(0);
  });

  it("only stops a job that is running or paused", () => {
    const queued = run({ type: "enqueue", job: job() });
    expect(jobsReducer(queued, { type: "stopping", id: "a", now: 1 })).toBe(queued);
    const running = jobsReducer(queued, { type: "start", id: "a", now: 0 });
    expect(jobsReducer(running, { type: "stopping", id: "a", now: 1 })[0]?.phase).toBe("stopping");
  });

  it("keeps the failed files of a finished job for retry, and dismisses by id", () => {
    const failedFile = file("bad.jpg");
    const jobs = run(
      { type: "enqueue", job: job("a") },
      { type: "enqueue", job: job("b") },
      { type: "start", id: "a", now: 0 },
      { type: "finish", id: "a", now: 10, failed: [{ name: "bad.jpg", error: "x", file: failedFile }], summary: emptySummary([failedFile]), stopped: false },
    );
    expect(jobs[0]?.failed[0]?.file).toBe(failedFile);
    expect(jobsReducer(jobs, { type: "dismiss", id: "a" }).map((entry) => entry.id)).toEqual(["b"]);
  });
});

describe("nextQueued", () => {
  it("runs one job at a time, the first queued once the slot is free", () => {
    const queued = run({ type: "enqueue", job: job("a") }, { type: "enqueue", job: job("b") });
    expect(nextQueued(queued)?.id).toBe("a");
    const running = jobsReducer(queued, { type: "start", id: "a", now: 0 });
    expect(nextQueued(running)).toBeUndefined();
    const paused = jobsReducer(running, { type: "pause", id: "a", now: 1 });
    expect(nextQueued(paused)).toBeUndefined();
    const finished = jobsReducer(paused, { type: "finish", id: "a", now: 2, failed: [], summary: emptySummary([]), stopped: false });
    expect(nextQueued(finished)?.id).toBe("b");
  });

  it("skips a blocked job", () => {
    const jobs = run({ type: "enqueue", job: createJob({ id: "x", files: [file("x.jpg")], blockedReason: "low_space" }) }, { type: "enqueue", job: job("b") });
    expect(nextQueued(jobs)?.id).toBe("b");
  });
});

describe("overallProgress", () => {
  it("is one bar over the jobs not ended yet, by their bytes", () => {
    const sent = (total: number, bytes: number) => ({ ...emptySummary([file("x", total)]), sentBytes: bytes });
    const big = { ...job("a"), phase: "running" as const, summary: sent(300, 150) };
    const waiting = { ...job("b"), summary: sent(100, 0) };
    const ended = { ...job("c"), phase: "finished" as const, summary: sent(900, 900) };
    expect(overallProgress([ended])).toBeNull();
    expect(overallProgress([big, waiting, ended])).toEqual({ value: 0.375, paused: false });
    expect(overallProgress([{ ...big, phase: "paused" }])).toEqual({ value: 0.5, paused: true });
  });
});
