// web/'s queueStatus, buildDiagnosticText and formatDuration cases (contract 1).
import { expect, test } from "nsh/test";
import { buildDiagnosticText, formatDuration, queueStatus } from "./queues";

test("queueStatus ranks attention above all remaining work", () => {
  expect(queueStatus({ attention_jobs: 1, remaining_jobs: 5, running_jobs: 2, total_jobs: 10 })).toBe("needsAttention");
});
test("queueStatus separates running remaining work from merely pending work", () => {
  expect(queueStatus({ remaining_jobs: 5, running_jobs: 2, total_jobs: 10 })).toBe("working");
  expect(queueStatus({ remaining_jobs: 5, running_jobs: 0, total_jobs: 10 })).toBe("pendingWork");
});
test("queueStatus treats finished history as settled and an empty queue as idle", () => {
  expect(queueStatus({ total_jobs: 10, processed_jobs: 10 })).toBe("settled");
  expect(queueStatus({})).toBe("idle");
});
test("buildDiagnosticText emits the operator block copied into reports", () => {
  expect(buildDiagnosticText("catalog_macro", { job_id: 42, kind: "generate_asset_derivatives", state: "retryable", attempt: 3, max_attempts: 50, last_error: "decode error" })).toBe(
    [
      "queue=catalog_macro",
      "job_id=42",
      "kind=generate_asset_derivatives",
      "state=retryable",
      "attempt=3/50",
      "created_at=",
      "scheduled_at=",
      "attempted_at=",
      "finalized_at=",
      "",
      "decode error",
    ].join("\n"),
  );
});
test("buildDiagnosticText keeps every field present when the sample is sparse", () => {
  expect(buildDiagnosticText("catalog_macro", {}).split("\n").slice(0, 9)).toEqual([
    "queue=catalog_macro",
    "job_id=",
    "kind=",
    "state=",
    "attempt=0/0",
    "created_at=",
    "scheduled_at=",
    "attempted_at=",
    "finalized_at=",
  ]);
});
test("formatDuration returns null while the server reports no sample", () => {
  expect(formatDuration(undefined)).toBe(null);
  expect(formatDuration(null)).toBe(null);
});
test("formatDuration switches unit and precision at each boundary", () => {
  expect(formatDuration(0)).toBe("0ms");
  expect(formatDuration(999)).toBe("999ms");
  expect(formatDuration(1000)).toBe("1.0s");
  expect(formatDuration(9_999)).toBe("10.0s");
  expect(formatDuration(10_000)).toBe("10s");
  expect(formatDuration(59_999)).toBe("60s");
  expect(formatDuration(60_000)).toBe("1.0m");
  expect(formatDuration(599_999)).toBe("10.0m");
  expect(formatDuration(600_000)).toBe("10m");
  expect(formatDuration(3_600_000)).toBe("1.0h");
  expect(formatDuration(5_400_000)).toBe("1.5h");
});
