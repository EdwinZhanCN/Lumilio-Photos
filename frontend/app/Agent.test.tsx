// The Agent island against a stubbed SSE stream: a turn streams, settles
// folded, expands to its answer, and continues in the panel; a paused action
// is confirmed and resumes the run.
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
const me = { body: { user_id: 1, username: "admin", display_name: "", role: "admin", permissions: [], is_active: true, created_at: "", updated_at: "" } };
const signedIn = {
  [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
  [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
  [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
  [`GET ${base}/api/v1/auth/me`]: me,
  [`GET ${base}/api/v1/auth/media-token`]: { body: { token: "mt1", expires_at: "2099-01-01T00:00:00Z" } },
  [`POST ${base}/api/v1/assets/list`]: { body: { items: [], limit: 50, offset: 0, total_visible: 0 } },
  [`POST ${base}/api/v1/assets/timeline`]: { body: { buckets: [], total_visible: 0 } },
};
const sse = (events: [string, unknown][]) => ({
  status: 200,
  headers: { "content-type": "text/event-stream" },
  body: events.map(([event, data]) => `event: ${event}\ndata: ${JSON.stringify(data)}\n\n`).join(""),
});
const run = "9c4931a0-0841-455b-9c58-f17b64438b7e";

test("a turn streams in the island, settles folded, expands, and continues in the panel", async () => {
  const bodies: string[] = [];
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 900,
    network: {
      ...signedIn,
      [`POST ${base}/api/v1/agent/chat`]: (request: { body?: string | null }) => {
        bodies.push(request.body ?? "");
        return sse([
          ["session_info", { run_id: run, thread_id: "th1" }],
          ["run_status", { run_id: run, status: "running" }],
          ["message", { output: "Deterministic Agen" }],
          ["message", { output: "t runtime response." }],
          ["run_status", { run_id: run, status: "completed" }],
          ["done", {}],
        ]);
      },
    },
  });
  await app.press("label:Ask Lumilio");
  await app.type("label:Ask Lumilio", "hello");
  await app.press("label:Send");
  await app.waitUntil(() => bodies.length === 1);
  expect(JSON.parse(bodies[0]!)).toEqual({ mode: "free", query: "hello" });
  await app.press("label:Show the steps");
  await app.waitFor("text:Deterministic Agent runtime response.");
  await app.press("label:Open in the Agent panel");
  await app.type("label:Message to Lumilio Agent", "again");
  await app.press("label:Send");
  await app.waitUntil(() => bodies.length === 2);
  expect(JSON.parse(bodies[1]!)).toEqual({ mode: "free", query: "again", thread_id: "th1" });
});

test("a paused action waits for Confirm, then resumes and shows the receipt", async () => {
  const bodies: string[] = [];
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 900,
    network: {
      ...signedIn,
      [`POST ${base}/api/v1/agent/chat`]: sse([
        ["session_info", { run_id: run, thread_id: "th1" }],
        ["action", { action: { interrupted: { InterruptContexts: [{ ID: "int1", IsRootCause: true, Info: { effect_id: "ef1", message: "Add 1 photo to Trip?" } }] } } }],
        ["run_status", { run_id: run, status: "awaiting_confirmation" }],
        ["done", {}],
      ]),
      [`POST ${base}/api/v1/agent/chat/resume`]: (request: { body?: string | null }) => {
        bodies.push(request.body ?? "");
        return sse([
          ["side_event", { type: "effect_receipt", receipt: { effect_id: "ef1", tool_name: "album_add", status: "committed", count: 1, message: "Added 1 photos to album" } }],
          ["message", { output: "Done." }],
          ["run_status", { run_id: run, status: "completed" }],
          ["done", {}],
        ]);
      },
    },
  });
  await app.press("label:Ask Lumilio");
  await app.type("label:Ask Lumilio", "add it");
  await app.press("label:Send");
  await app.waitFor("text:Add 1 photo to Trip?");
  await app.press("label:Confirm");
  await app.waitUntil(() => bodies.length === 1);
  expect(JSON.parse(bodies[0]!)).toEqual({ thread_id: "th1", targets: { int1: { approved: true } } });
  await app.press("label:Show the steps");
  await app.waitFor("text:Added 1 photos to album");
  await app.waitFor("text:Done.");
});
