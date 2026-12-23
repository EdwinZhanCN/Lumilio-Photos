// The Agent island against a stubbed SSE stream: a turn streams, settles
// folded, expands to its answer, and continues in the panel's composer; a
// paused action is confirmed in the expanded island, resumes the run, and its
// receipt is the approval step's outcome; tool steps show in the panel. The
// panel says why the Agent is off, and the viewer's chip follows the photo.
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
const capabilities = (availability: "ready" | "disabled" | "not_configured") => ({
  body: { llm: { availability, agent_enabled: availability !== "disabled", configured: availability === "ready" }, ml: { tasks: {} } },
});
const me = { body: { user_id: 1, username: "admin", display_name: "", role: "admin", permissions: [], is_active: true, created_at: "", updated_at: "" } };
const signedIn = {
  [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
  [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
  [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
  [`GET ${base}/api/v1/auth/me`]: me,
  [`GET ${base}/api/v1/auth/media-token`]: { body: { token: "mt1", expires_at: "2099-01-01T00:00:00Z" } },
  [`POST ${base}/api/v1/assets/list`]: { body: { items: [], limit: 50, offset: 0, total_visible: 0 } },
  [`POST ${base}/api/v1/assets/timeline`]: { body: { buckets: [], total_visible: 0 } },
  [`GET ${base}/api/v1/assets/*/thumbnail*`]: { status: 200, headers: { "content-type": "image/svg+xml" }, body: '<svg xmlns="http://www.w3.org/2000/svg" width="3" height="2"/>' },
  // web/'s gate: the island offers the Agent only once the Server says it is ready.
  [`GET ${base}/api/v1/capabilities`]: capabilities("ready"),
};
function photo(n: number) {
  const id = `00000000-0000-4000-8000-${String(n).padStart(12, "0")}`;
  const taken = "2025-03-10T10:00:00Z";
  return {
    id: `media:${id}`,
    type: "media_item",
    media_item: {
      media_item_id: id,
      media_kind: "photo",
      composition: { component_count: 1, has_raw: false, has_jpeg: true, has_live_video: false },
      primary_asset: {
        asset_id: id,
        content_id: id,
        type: "PHOTO",
        original_filename: `IMG_${n}.jpg`,
        mime_type: "image/jpeg",
        upload_time: taken,
        taken_time: taken,
        lifecycle_state: "active",
        status: { state: "completed" },
        owner_id: 1,
        width: 3000,
        height: 2000,
        duration: null,
        specific_metadata: {},
      },
    },
  };
}
const photos = [photo(1), photo(2)];
const wall = {
  [`POST ${base}/api/v1/assets/list`]: { body: { items: photos, total_visible: 2, offset: 0, limit: 50 } },
  [`POST ${base}/api/v1/assets/timeline`]: { body: { buckets: [], total_visible: 2 } },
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
        if (bodies.length === 3) return sse([["error", { message: "offline" }]]);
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
  await app.press("label:Maximise the panel");
  await app.press("label:Restore panel size");
  await app.type("label:Message to Lumilio Agent", "again");
  await app.press("label:Send");
  await app.waitUntil(() => bodies.length === 2);
  expect(JSON.parse(bodies[1]!)).toEqual({ mode: "free", query: "again", thread_id: "th1" });
  await app.press("label:New conversation");
  await app.waitFor("text:Ask about your assets, or choose a quick action.");
  await app.type("label:Message to Lumilio Agent", "fresh");
  await app.press("label:Send");
  await app.waitUntil(() => bodies.length === 3);
  expect(JSON.parse(bodies[2]!)).toEqual({ mode: "free", query: "fresh" });
  await app.press("label:Retry");
  await app.waitUntil(() => bodies.length === 4);
  expect(bodies[3]).toBe(bodies[2]);
});

// DESIGN.md "Lumi": the pose is the Agent's state, and only a run that
// succeeds while it is watched is celebrated, once.
test("Lumi's pose follows the run in the island and the panel", async () => {
  let sent = 0;
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 900,
    network: {
      ...signedIn,
      [`POST ${base}/api/v1/agent/chat`]: () => {
        sent++;
        if (sent === 2) return sse([["error", { message: "offline" }]]);
        const start = sse([
          ["session_info", { run_id: run, thread_id: "th1" }],
          ["run_status", { run_id: run, status: "running" }],
          ["message", { output: "Found" }],
        ]);
        const end = sse([
          ["message", { output: " them." }],
          ["run_status", { run_id: run, status: "completed" }],
          ["done", {}],
        ]);
        return { ...start, parts: [{ delay: 1000, body: end.body }] };
      },
    },
  });
  const pose = (name: string) => app.waitFor(`id:lumi-${name}`);
  await pose("idle");
  await app.press("label:Ask Lumilio");
  await pose("curious");
  await app.type("label:Ask Lumilio", "find them");
  await app.press("label:Send");
  await pose("jump");
  await pose("happy");
  await pose("curious");
  // Turning the Agent off and on again is not another success.
  await app.press("label:Back to search");
  await pose("idle");
  await app.press("label:Ask Lumilio");
  expect(app.count("id:lumi-happy")).toBe(0);
  await pose("curious");
  await app.press("label:Show the steps");
  await app.press("label:Open in the Agent panel");
  await pose("idle");
  // A failed run is not celebrated.
  await app.type("label:Message to Lumilio Agent", "again");
  await app.press("label:Send");
  await app.waitFor("label:Retry");
  expect(app.count("id:lumi-happy")).toBe(0);
  expect(app.count("id:lumi-idle")).toBe(1);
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
  await app.waitFor("id:lumi-surprised");
  await app.press("label:Confirm");
  await app.waitUntil(() => bodies.length === 1);
  expect(JSON.parse(bodies[0]!)).toEqual({ thread_id: "th1", targets: { int1: { approved: true } } });
  await app.press("label:Show the steps");
  await app.waitFor("text:Done.");
  // web/'s island trace: the approval step carries the receipt.
  await app.press("label:Show all steps");
  await app.press("label:Confirm");
  await app.waitFor("text:Added 1 photos to album");
});

test("the panel shows the run's tool steps and a paused action as an approval card", async () => {
  const bodies: string[] = [];
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 900,
    network: {
      ...signedIn,
      [`POST ${base}/api/v1/agent/chat`]: (request: { body?: string | null }) => {
        bodies.push(request.body ?? "");
        return bodies.length === 1
          ? sse([
              ["session_info", { run_id: run, thread_id: "th1" }],
              ["side_event", { type: "tool_execution", tool: { name: "find_assets", executionId: "x1" }, execution: { status: "running" } }],
              [
                "side_event",
                { type: "tool_execution", tool: { name: "find_assets", executionId: "x1" }, execution: { status: "success", message: "Found 3 photos" }, data: { refId: "r1", count: 3 } },
              ],
              ["message", { output: "Here they are." }],
              ["run_status", { run_id: run, status: "completed" }],
              ["done", {}],
            ])
          : sse([
              ["session_info", { run_id: run, thread_id: "th1" }],
              ["action", { action: { interrupted: { InterruptContexts: [{ ID: "int1", IsRootCause: true, Info: { effect_id: "ef1", message: "Add 3 photos to Trip?" } }] } } }],
              ["run_status", { run_id: run, status: "awaiting_confirmation" }],
              ["done", {}],
            ]);
      },
    },
  });
  await app.press("label:Ask Lumilio");
  await app.type("label:Ask Lumilio", "find them");
  await app.press("label:Send");
  await app.press("label:Show the steps");
  await app.waitFor("text:Here they are.");
  // The island's step list names each step with its count.
  await app.press("label:Show all steps");
  await app.press("label:find_assets (3)");
  await app.press("label:Open in the Agent panel");
  // The panel's AgentSteps row is the step's summary.
  await app.waitFor("text:Found 3 photos");
  await app.type("label:Message to Lumilio Agent", "add them");
  await app.press("label:Send");
  await app.waitUntil(() => bodies.length === 2);
  expect(JSON.parse(bodies[1]!)).toEqual({ mode: "free", query: "add them", thread_id: "th1" });
  await app.waitFor("label:Confirmation required");
  await app.waitFor("text:Add 3 photos to Trip?");
});

// web/'s contributor effect unregisters before each change: dropping the
// viewing chip drops it for that photo only. (It stayed dropped before.)
test("a dropped viewing chip stays off for that photo and returns for the next", async () => {
  const bodies: string[] = [];
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 900,
    network: {
      ...signedIn,
      ...wall,
      [`POST ${base}/api/v1/agent/chat`]: (request: { body?: string | null }) => {
        bodies.push(request.body ?? "");
        return sse([
          ["message", { output: "Received" }],
          ["done", {}],
        ]);
      },
    },
  });
  await app.press("label:Photo: IMG_1.jpg");
  await app.press("label:Ask Lumilio about this asset");
  await app.press("label:Remove Viewing asset");
  await app.waitFor("label:Remove Viewing asset", { state: "gone" });
  await app.keyboard.press("right");
  await app.waitFor("text:2 of 2");
  await app.waitFor("label:Remove Viewing asset");
  await app.type("label:Message to Lumilio Agent", "describe");
  await app.press("label:Send");
  await app.waitUntil(() => bodies.length === 1);
  expect(JSON.parse(bodies[0]!).context).toEqual([{ type: "viewing", label: "Viewing asset", asset_ids: [photos[1]!.media_item.primary_asset.asset_id] }]);
});

// web/'s unavailable panel: one sentence with a link to Settings → AI for an
// administrator, no composer, and the capability read again on open.
test("the panel says the Agent is off, links to AI settings, and reads the capability again when it opens", async () => {
  let availability: "ready" | "disabled" = "disabled";
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 900,
    network: { ...signedIn, ...wall, [`GET ${base}/api/v1/capabilities`]: () => capabilities(availability) },
  });
  await app.waitFor("label:Photo: IMG_1.jpg");
  // The island stays a search field while the Agent is off.
  await app.waitFor("label:Ask Lumilio", { state: "gone" });
  await app.press("label:Photo: IMG_1.jpg");
  await app.press("label:Ask Lumilio about this asset");
  await app.waitFor("text:Lumilio Agent is turned off, and everything else works without it.");
  await app.waitFor("label:Lumilio Agent >> text:Disabled");
  await app.waitFor("id:lumi-sleep");
  await app.waitFor("label:Open AI settings");
  await app.waitFor("label:Message to Lumilio Agent", { state: "gone" });
  await app.press("label:Lumilio Agent >> label:Close");
  availability = "ready";
  await app.press("label:Ask Lumilio about this asset");
  await app.waitFor("label:Lumilio Agent >> text:Ready");
  await app.waitFor("id:lumi-sleep", { state: "gone" });
  await app.waitFor("label:Message to Lumilio Agent");
  await app.waitFor("label:Open AI settings", { state: "gone" });
});

// web/'s ChatMessages renders the answer as Markdown (Streamdown): bold and
// lists show formatted, never their `**` and `-` markers, also while the
// answer streams; a link opens a page of the app, or a web page outside it.
test("a reply's Markdown shows formatted, also as it streams, and its links open", async () => {
  const bodies: string[] = [];
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 900,
    network: {
      ...signedIn,
      [`POST ${base}/api/v1/agent/chat`]: (request: { body?: string | null }) => {
        bodies.push(request.body ?? "");
        if (bodies.length === 1)
          return sse([
            ["session_info", { run_id: run, thread_id: "th1" }],
            ["run_status", { run_id: run, status: "running" }],
            ["message", { output: "Here is **bo" }],
            ["message", { output: "ld** news:\n\n- first item\n- second item\n\nSee [the insights](/collections/utilities/insights) or [the guide](https://example.com/guide)." }],
            ["run_status", { run_id: run, status: "completed" }],
            ["done", {}],
          ]);
        // The second answer's end arrives a second after its start.
        return {
          ...sse([
            ["session_info", { run_id: run, thread_id: "th1" }],
            ["run_status", { run_id: run, status: "running" }],
            ["message", { output: "Still **stre" }],
          ]),
          parts: [
            {
              delay: 1000,
              body: sse([
                ["message", { output: "aming** here." }],
                ["run_status", { run_id: run, status: "completed" }],
                ["done", {}],
              ]).body,
            },
          ],
        };
      },
    },
  });
  const markers = () => app.texts().filter((text) => text.includes("**") || text.includes("](") || /^\s*- /m.test(text));
  await app.press("label:Ask Lumilio");
  await app.type("label:Ask Lumilio", "hello");
  await app.press("label:Send");
  await app.press("label:Show the steps");
  await app.waitFor("text:Here is bold news:");
  await app.waitFor("text:first item");
  await app.waitFor("text:second item");
  expect(markers()).toEqual([]);
  await app.press("label:Open in the Agent panel");
  await app.waitFor("label:Lumilio Agent >> text:Here is bold news:");
  await app.type("label:Message to Lumilio Agent", "more");
  await app.press("label:Send");
  // Half a word in bold shows bold while it streams, then the whole answer.
  await app.waitFor("text:Still stre");
  expect(markers()).toEqual([]);
  await app.waitFor("text:Still streaming here.");
  expect(markers()).toEqual([]);
  await app.press("label:Lumilio Agent >> text:the guide");
  await app.waitUntil(() => app.openedUrls().includes("https://example.com/guide"));
  await app.press("label:Lumilio Agent >> text:the insights");
  await app.waitFor("text:The focal lengths you shoot at most.");
});

test("the viewer's Agent panel keeps its resized width within bounds across a close", async () => {
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 900,
    network: { ...signedIn, ...wall, [`GET ${base}/api/v1/capabilities`]: capabilities("disabled") },
  });
  await app.press("label:Photo: IMG_1.jpg");
  const ask = "label:Ask Lumilio about this asset";
  await app.press(ask);
  const handle = "label:Resize the Agent panel";
  await app.waitFor(handle);
  const width = () => app.layout("label:Lumilio Agent")?.width;
  await app.drag(handle, { x: -350, y: 0 });
  await app.waitUntil(() => width() === 640);
  await app.drag(handle, { x: 350, y: 0 });
  await app.waitUntil(() => width() === 320);
  await app.press("label:Lumilio Agent >> label:Close");
  await app.press(ask);
  await app.waitUntil(() => width() === 320);
});

test("Escape closes the narrow Agent sheet and leaves the photo open", async () => {
  const app = await openApp({
    platform: "web",
    width: 800,
    height: 900,
    network: { ...signedIn, ...wall, [`GET ${base}/api/v1/capabilities`]: capabilities("disabled") },
  });
  await app.press("label:Photo: IMG_1.jpg");
  await app.press("label:Ask Lumilio about this asset");
  await app.waitFor("label:Lumilio Agent >> label:Close");
  expect(app.count("label:Resize the Agent panel")).toBe(0);
  await app.keyboard.press("escape");
  await app.waitFor("label:Lumilio Agent >> label:Close", { state: "gone" });
  expect(app.count("id:viewer")).toBe(1);
});
