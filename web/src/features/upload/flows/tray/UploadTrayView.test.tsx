import "@/styles/App.css";
import { useState } from "react";
import { afterEach, describe, expect, it, vi } from "vite-plus/test";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import { emptySummary, type JobSummary } from "../../model/job-summary.ts";
import { createMeter, recordSample, type TransferMeter } from "../../model/transfer-meter.ts";
import { createJob, type UploadJob } from "../../state/jobs.ts";
import UploadTrayView, { type UploadTrayViewProps } from "./UploadTrayView.tsx";

const MB = 1024 * 1024;

/** A meter that has measured a steady transfer long enough to estimate. */
function steadyMeter(bytesPerSecond: number, samples = 12): TransferMeter {
  let meter = createMeter();
  meter = recordSample(meter, { now: 0, sentBytes: 0, fraction: 0 });
  for (let step = 1; step <= samples; step++) {
    meter = recordSample(meter, {
      now: step * 250,
      sentBytes: (bytesPerSecond * step * 250) / 1000,
      fraction: step / 40,
    });
  }
  return meter;
}

function summary(overrides: Partial<JobSummary>): JobSummary {
  return { ...emptySummary([]), ...overrides };
}

function job(overrides: Partial<UploadJob> & { id?: string }): UploadJob {
  return {
    ...createJob({
      id: overrides.id ?? "job-1",
      files: [new File(["x"], "DSCF4821.RAF")],
      repositoryName: "Primary Repository",
    }),
    ...overrides,
  };
}

const running = (overrides: Partial<UploadJob> = {}): UploadJob =>
  job({
    phase: "running",
    meter: steadyMeter(131 * MB),
    summary: summary({
      totalFiles: 5000,
      totalBytes: 600_000 * MB,
      sentFiles: 1500,
      sentBytes: 180_000 * MB,
      skippedFiles: 212,
      remainingFiles: 3288,
      remainingBytes: 5240 * MB,
      currentFileName: "DSCF4821.RAF",
    }),
    ...overrides,
  });

function handlers(): Pick<
  UploadTrayViewProps,
  "onPause" | "onResume" | "onStop" | "onRetry" | "onDismiss"
> {
  return {
    onPause: vi.fn(),
    onResume: vi.fn(),
    onStop: vi.fn(),
    onRetry: vi.fn(),
    onDismiss: vi.fn(),
  };
}

afterEach(() => {
  vi.useRealTimers();
});

describe("UploadTrayView", () => {
  it("renders nothing when no job exists", async () => {
    const screen = await renderWithProviders(<UploadTrayView jobs={[]} {...handlers()} />);
    expect(screen.getByRole("region").elements()).toHaveLength(0);
  });

  it("shows one line while running: percent, a bar, Pause, and Stop", async () => {
    const actions = handlers();
    const screen = await renderWithProviders(<UploadTrayView jobs={[running()]} {...actions} />);

    await expect
      .element(screen.getByRole("progressbar", { name: t("upload.tray.progress") }))
      .toHaveAttribute("aria-valuenow", "30");
    await expect.element(screen.getByText("30%")).toBeVisible();
    await screen.getByRole("button", { name: t("upload.tray.pause") }).click();
    expect(actions.onPause).toHaveBeenCalledWith("job-1");
    await screen.getByRole("button", { name: t("upload.tray.stop") }).click();
    expect(actions.onStop).toHaveBeenCalledWith("job-1");
    // The graph and its facts wait behind the expand control.
    expect(screen.getByText(t("upload.tray.sending")).elements()).toHaveLength(0);
  });

  it("expands to the graph, the speed now, a rounded time left, and what is left", async () => {
    const screen = await renderWithProviders(<UploadTrayView jobs={[running()]} {...handlers()} />);
    await screen.getByRole("button", { name: t("upload.tray.expand") }).click();

    await expect
      .element(
        screen.getByText(
          t("upload.tray.uploadingTo", {
            count: 5000,
            repository: "Primary Repository",
          }),
        ),
      )
      .toBeVisible();
    await expect.element(screen.getByText(t("upload.tray.speed", { rate: "131 MB" }))).toBeVisible();
    await expect.element(screen.getByText("DSCF4821.RAF")).toBeVisible();
    await expect.element(screen.getByText("3,288")).toBeVisible();
    // 5240 MB at 131 MB a second is 40 seconds, said as a band, never counted down.
    await expect
      .element(screen.getByText(t("upload.tray.timeLeft.seconds", { count: 40 })))
      .toBeVisible();
    await expect
      .element(screen.getByText(t("upload.tray.duplicates", { count: 212 })))
      .toBeVisible();
  });

  it("holds the time left back until there are enough samples", async () => {
    const screen = await renderWithProviders(
      <UploadTrayView jobs={[running({ meter: steadyMeter(131 * MB, 3) })]} {...handlers()} />,
    );
    await screen.getByRole("button", { name: t("upload.tray.expand") }).click();
    await expect.element(screen.getByText(t("upload.tray.timeLeftLabel"))).toBeVisible();
    expect(screen.getByText(/About \d+ seconds/).elements()).toHaveLength(0);
  });

  it("says paused and offers Resume", async () => {
    const actions = handlers();
    const screen = await renderWithProviders(
      <UploadTrayView jobs={[running({ phase: "paused" })]} {...actions} />,
    );
    await screen.getByRole("button", { name: t("upload.tray.expand") }).click();
    await expect.element(screen.getByText(t("upload.tray.paused"))).toBeVisible();
    expect(screen.getByRole("button", { name: t("upload.tray.pause") }).elements()).toHaveLength(0);
    await screen.getByRole("button", { name: t("upload.tray.resume") }).click();
    expect(actions.onResume).toHaveBeenCalledWith("job-1");
  });

  it("keeps the record when finished, with the count and the elapsed time", async () => {
    const actions = handlers();
    const finished = running({
      phase: "finished",
      elapsedMs: 58_000,
      summary: summary({
        totalFiles: 5000,
        sentFiles: 4788,
        skippedFiles: 212,
        remainingFiles: 0,
        totalBytes: 100 * MB,
        sentBytes: 90 * MB,
        skippedBytes: 10 * MB,
      }),
    });
    const screen = await renderWithProviders(<UploadTrayView jobs={[finished]} {...actions} />);

    await expect
      .element(
        screen.getByText(
          t("upload.tray.finished", {
            count: 4788,
            duration: t("upload.tray.duration.seconds", { count: 58 }),
          }),
        ),
      )
      .toBeVisible();
    await expect
      .element(screen.getByRole("progressbar", { name: t("upload.tray.progress") }))
      .toHaveAttribute("aria-valuenow", "100");
    // No live facts, no speed hairline, no Pause.
    expect(screen.getByText(t("upload.tray.sending")).elements()).toHaveLength(0);
    expect(screen.getByRole("button", { name: t("upload.tray.pause") }).elements()).toHaveLength(0);
    await expect.element(screen.getByRole("link", { name: t("upload.tray.history") })).toBeVisible();
    await screen.getByRole("button", { name: t("upload.tray.close") }).click();
    expect(actions.onDismiss).toHaveBeenCalledWith("job-1");
  });

  it("offers Retry only when something failed, and only once the job has ended", async () => {
    const actions = handlers();
    const failedFile = new File(["x"], "bad.jpg");
    const failedSummary = summary({ totalFiles: 10, sentFiles: 7, failedFiles: 3 });

    const duringRun = await renderWithProviders(
      <UploadTrayView
        jobs={[running({ summary: failedSummary })]}
        {...actions}
      />,
    );
    await duringRun.getByRole("button", { name: t("upload.tray.expand") }).click();
    await expect.element(duringRun.getByText(t("upload.tray.failed", { count: 3 }))).toBeVisible();
    expect(duringRun.getByRole("button", { name: t("upload.tray.retry") }).elements()).toHaveLength(
      0,
    );
    await duringRun.unmount();

    const ended = await renderWithProviders(
      <UploadTrayView
        jobs={[
          running({
            phase: "finished",
            summary: failedSummary,
            failed: [{ name: "bad.jpg", error: "x", file: failedFile }],
          }),
        ]}
        {...actions}
      />,
    );
    await ended.getByRole("button", { name: t("upload.tray.retry") }).click();
    expect(actions.onRetry).toHaveBeenCalledWith("job-1");
  });

  it("says why an upload could not start, inside the tray", async () => {
    const actions = handlers();
    const blocked = job({
      phase: "blocked",
      blockedReason: "low_space",
      files: [new File(["x"], "a.jpg"), new File(["y"], "b.jpg")],
    });
    const screen = await renderWithProviders(<UploadTrayView jobs={[blocked]} {...actions} />);

    await expect
      .element(screen.getByText(t("upload.tray.notStarted", { count: 2 })))
      .toBeVisible();
    await expect.element(screen.getByText(t("upload.blocked.lowSpace"))).toBeVisible();
    await screen.getByRole("button", { name: t("upload.tray.retry") }).click();
    expect(actions.onRetry).toHaveBeenCalledWith("job-1");
  });

  it("says offline when the browser is offline", async () => {
    const offline = job({ phase: "blocked", blockedReason: "offline" });
    const screen = await renderWithProviders(<UploadTrayView jobs={[offline]} {...handlers()} />);
    await expect.element(screen.getByText(t("upload.blocked.offline"))).toBeVisible();
  });

  it("holds every job in one tray, queued ones as a single line", async () => {
    const actions = handlers();
    const screen = await renderWithProviders(
      <UploadTrayView
        jobs={[running(), job({ id: "job-2", phase: "queued" })]}
        {...actions}
      />,
    );
    await expect.element(screen.getByText(t("upload.tray.queued"))).toBeVisible();
    await screen.getByRole("button", { name: t("upload.tray.cancel") }).click();
    expect(actions.onStop).toHaveBeenCalledWith("job-2");
  });

  it("changes its text at most twice a second", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "Date"] });
    const actions = handlers();
    const at = (remainingFiles: number) =>
      running({
        summary: summary({
          totalFiles: 5000,
          totalBytes: 600_000 * MB,
          remainingFiles,
          remainingBytes: 5240 * MB,
        }),
      });
    const feed: { set: (jobs: UploadJob[]) => void } = { set: () => undefined };
    function Harness() {
      const [jobs, setJobs] = useState([at(4000)]);
      feed.set = setJobs;
      return <UploadTrayView jobs={jobs} {...actions} />;
    }

    const screen = await renderWithProviders(<Harness />);
    await screen.getByRole("button", { name: t("upload.tray.expand") }).click();
    await expect.element(screen.getByText("4,000")).toBeVisible();

    const text = () => document.querySelector("section[aria-label]")?.textContent ?? "";
    // Three updates inside half a second: none of them is shown yet.
    for (const remaining of [3900, 3800, 3700]) {
      feed.set([at(remaining)]);
      await vi.advanceTimersByTimeAsync(100);
    }
    expect(text()).toContain("4,000");
    expect(text()).not.toContain("3,700");

    // After the interval the newest one is shown, and the ones between never were.
    await vi.advanceTimersByTimeAsync(400);
    await vi.waitFor(() => expect(text()).toContain("3,700"));
    expect(text()).not.toContain("3,800");
  });
});
