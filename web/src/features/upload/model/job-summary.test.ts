import { describe, expect, it } from "vite-plus/test";
import type { FileUploadProgress } from "../modules/process/types.ts";
import {
  completionFraction,
  emptySummary,
  percentComplete,
  summarizeProgress,
} from "./job-summary.ts";

const item = (
  status: FileUploadProgress["status"],
  size: number,
  progress = 0,
  fileName = `${status}-${size}.jpg`,
): FileUploadProgress => ({
  fileName,
  size,
  progress,
  status,
  sessionId: `${fileName}-${status}`,
  isChunked: false,
});

describe("summarizeProgress", () => {
  it("falls back to the planned totals before any file reports", () => {
    const fallback = emptySummary([{ size: 10 }, { size: 30 }]);
    expect(summarizeProgress([], fallback)).toBe(fallback);
    expect(fallback.totalBytes).toBe(40);
    expect(fallback.remainingFiles).toBe(2);
  });

  it("counts files and bytes by what happened to them", () => {
    const summary = summarizeProgress(
      [
        item("completed", 100),
        item("processing", 100),
        item("duplicate", 50),
        item("failed", 20),
        item("stopped", 10),
        item("uploading", 200, 25, "current.raf"),
        item("pending", 300),
      ],
      emptySummary([]),
    );
    expect(summary.totalFiles).toBe(7);
    expect(summary.totalBytes).toBe(780);
    expect(summary.sentFiles).toBe(2);
    expect(summary.sentBytes).toBe(250);
    expect(summary.skippedFiles).toBe(1);
    expect(summary.failedFiles).toBe(1);
    expect(summary.stoppedFiles).toBe(1);
    expect(summary.remainingFiles).toBe(2);
    expect(summary.remainingBytes).toBe(150 + 300);
    expect(summary.currentFileName).toBe("current.raf");
  });
});

describe("completion", () => {
  it("counts sent, skipped, and failed bytes as resolved", () => {
    const summary = summarizeProgress(
      [item("completed", 50), item("duplicate", 25), item("failed", 25), item("pending", 100)],
      emptySummary([]),
    );
    expect(completionFraction(summary)).toBe(0.5);
    expect(percentComplete(summary)).toBe(50);
  });

  it("does not read 100 percent until everything is resolved", () => {
    const summary = summarizeProgress(
      [item("completed", 999), item("uploading", 1, 0)],
      emptySummary([]),
    );
    expect(percentComplete(summary)).toBe(99);
  });

  it("falls back to file counts for empty files", () => {
    const summary = summarizeProgress([item("completed", 0), item("pending", 0)], emptySummary([]));
    expect(completionFraction(summary)).toBe(0.5);
  });
});
