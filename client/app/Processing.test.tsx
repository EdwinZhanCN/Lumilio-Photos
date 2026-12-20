// Processing against a stubbed snapshot: the status sentence counts the failed
// files, the failing stage is listed under Needs attention with Retry all,
// which posts the stage retry and says how many were queued; its failed file
// retries with the stage's task and shows its details; the pipeline table
// shows each stage's counts; Diagnostics shows a queue's error sample.
import { expect, open, test } from "nsh/test";

const base = "*";
const locks = { handlers: { "locks.acquire": "1", "locks.release": null } };
type Options = NonNullable<Parameters<typeof open>[1]>;
async function openApp(options: Options) {
  try {
    return await open("./App.tsx", { ...options, host: locks });
  } catch (error) {
    if ((error as { code?: string }).code !== "ERR_NSH_TEST_UNSUPPORTED") throw error;
    return await open("./App.tsx", options);
  }
}
const admin = { user_id: 1, username: "admin", display_name: "", role: "admin", is_active: true, permissions: [], created_at: "2025-01-01T00:00:00Z", updated_at: "" };
const stage = (id: string, group: string, counts: { queued?: number; running?: number; failed?: number }) => ({
  id,
  group,
  unit: "files",
  status: counts.failed ? "attention" : counts.running ? "working" : "idle",
  queued: counts.queued ?? 0,
  running: counts.running ?? 0,
  failed: counts.failed ?? 0,
  retrying: 0,
  remaining: 0,
  retryable: true,
});

test("a failing stage retries, and the pipeline shows each stage's counts", async () => {
  const retries: string[] = [];
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
      [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
      [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
      [`GET ${base}/api/v1/auth/me`]: { body: admin },
      [`GET ${base}/api/v1/admin/processing`]: {
        body: {
          overview: { failed_media: 3, media_in_progress: 0, catalog_pending: 0, running: 0, media_total: 40 },
          stages: [stage("metadata", "media", {}), stage("thumbnails", "media", { failed: 3 }), stage("analysis", "media", { queued: 7, running: 1 })],
        },
      },
      [`GET ${base}/api/v1/admin/processing/stages/thumbnails/items*`]: {
        body: { items: [{ subject_id: "s1", asset_id: "a1", label: "IMG_0001.HEIC", reason_code: "unsupported_media", attempts: 3, updated_at: "2026-12-01T10:00:00Z" }], next_cursor: "n" },
      },
      [`POST ${base}/api/v1/assets/a1/reprocess`]: (request: { body?: string | null }) => {
        retries.push(`reprocess ${request.body}`);
        return { body: {} };
      },
      [`GET ${base}/api/v1/admin/processing/diagnostics*`]: {
        body: {
          available: 1,
          scheduled: 0,
          running: 1,
          retryable: 1,
          completed: 120,
          discarded: 2,
          cancelled: 0,
          queues: [
            {
              name: "catalog_macro",
              remaining_jobs: 3,
              attention_jobs: 1,
              running_jobs: 1,
              total_jobs: 125,
              latest_activity_at: "2026-12-01T10:00:00Z",
              average_runtime_ms: 1500,
              average_latency_ms: 250,
              error_samples: [{ job_id: 42, kind: "generate_asset_derivatives", state: "retryable", attempt: 3, max_attempts: 50, last_error: "decode error" }],
            },
          ],
        },
      },
      [`POST ${base}/api/v1/admin/processing/stages/thumbnails/retry`]: () => {
        retries.push("thumbnails");
        return { body: { accepted: 3 } };
      },
    },
  });
  await app.press("label:Settings");
  await app.press("label:Processing");
  await app.waitFor("text:3 files need attention.");
  await app.waitFor("text:Needs attention");
  await app.press("label:Retry all");
  await app.waitUntil(() => retries.length === 1);
  await app.waitFor("text:3 queued for retry");
  // The failed file: its reason, its own retry (the stage's task), and details.
  await app.waitFor("text:IMG_0001.HEIC");
  await app.waitFor("text:Format not supported");
  await app.press("label:Retry");
  await app.waitUntil(() => retries.length === 2);
  expect(retries[1]).toBe('reprocess {"tasks":["derivatives"]}');
  await app.press("label:Details");
  await app.waitFor("role:dialog >> text:Why this file did not finish.");
  await app.waitFor("role:dialog >> text:a1");
  await app.press("role:dialog >> label:Close >> nth=0");
  await app.waitFor("text:More failed files");

  // Diagnostics: delivery totals, the queue, and its error sample.
  await app.press("label:Diagnostics");
  await app.waitFor("role:dialog >> text:ACTIVE DELIVERIES");
  await app.waitFor("role:dialog >> text:Catalog processing");
  await app.press("label:Review 1 error");
  await app.waitFor("role:dialog >> text:decode error");
  await app.waitFor("role:dialog >> text:Attempt 3 of 50");
  await app.waitFor("role:dialog >> text:Build previews");
  await app.press("role:dialog >> label:Close >> nth=0");
  expect(app.count("role:table >> role:row")).toBe(4);
  await app.waitFor("role:table >> text:Thumbnails");
  await app.waitFor("role:table >> text:7");
});
