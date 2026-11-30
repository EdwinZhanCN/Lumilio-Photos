import { describe, expect, it } from "vite-plus/test";
import { emptySummary } from "../model/job-summary.ts";
import { createJob, isActivePhase, jobsReducer, type UploadJob } from "./jobs.ts";

const file = (name: string, size = 10) => new File([new Uint8Array(size)], name);

const run = (...actions: Parameters<typeof jobsReducer>[1][]) =>
  actions.reduce<UploadJob[]>((jobs, action) => jobsReducer(jobs, action), []);

const job = (id = "a", files = [file("a.jpg")]) => createJob({ id, files });

describe("jobsReducer", () => {
  it("queues a job, or blocks one that cannot start", () => {
    expect(job().phase).toBe("queued");
    const blocked = createJob({ id: "b", files: [file("b.jpg")], blockedReason: "offline" });
    expect(blocked.phase).toBe("blocked");
    expect(isActivePhase(blocked.phase)).toBe(false);
  });

  it("moves through start, pause, resume, and finish", () => {
    const jobs = run(
      { type: "enqueue", job: job() },
      { type: "start", id: "a", now: 0 },
      { type: "pause", id: "a", now: 1000 },
    );
    expect(jobs[0]?.phase).toBe("paused");
    const resumed = jobsReducer(jobs, { type: "resume", id: "a", now: 5000 });
    expect(resumed[0]?.phase).toBe("running");
    expect(resumed[0]?.meter.pausedMs).toBe(4000);

    const finished = jobsReducer(resumed, {
      type: "finish",
      id: "a",
      now: 6000,
      failed: [],
      summary: emptySummary([]),
      stopped: false,
    });
    expect(finished[0]?.phase).toBe("finished");
    expect(finished[0]?.elapsedMs).toBe(2000);
  });

  it("ignores progress for a job that is not being sent", () => {
    const jobs = run({ type: "enqueue", job: job() });
    const next = jobsReducer(jobs, {
      type: "progress",
      id: "a",
      summary: emptySummary([file("x")]),
      now: 10,
    });
    expect(next).toBe(jobs);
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
      {
        type: "finish",
        id: "a",
        now: 10,
        failed: [{ name: "bad.jpg", error: "x", file: failedFile }],
        summary: emptySummary([failedFile]),
        stopped: false,
      },
    );
    expect(jobs[0]?.failed[0]?.file).toBe(failedFile);
    expect(jobsReducer(jobs, { type: "dismiss", id: "a" }).map((entry) => entry.id)).toEqual(["b"]);
  });
});
