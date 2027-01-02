// Settings → AI against a stubbed Server: the sentence over what Lumi has read,
// a node that cannot be reached, each capability with its coverage, its switch
// and Reindex, which reads only the missing assets unless asked for all, and
// Lumi Agent's own draft.
import { expect, open, test } from "nsh/test";

const base = "*";
type Options = NonNullable<Parameters<typeof open>[1]>;
async function openApp(options: Options) {
  try {
    return await open("./App.tsx", { ...options, host: { handlers: { "locks.acquire": "1", "locks.release": null } } });
  } catch (error) {
    if ((error as { code?: string }).code !== "ERR_NSH_TEST_UNSUPPORTED") throw error;
    return await open("./App.tsx", options);
  }
}
const signedIn = {
  [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
  [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
  [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
  [`GET ${base}/api/v1/auth/me`]: { body: { user_id: 1, username: "admin", display_name: "", role: "admin", permissions: [], is_active: true, created_at: "", updated_at: "" } },
  [`POST ${base}/api/v1/assets/list`]: { body: { items: [], limit: 50, offset: 0, total_visible: 0 } },
};
const task = (indexed: number, total: number) => ({ indexed_count: indexed, total_count: total, queued_jobs: 8, coverage: total ? indexed / total : 0 });
const studio = {
  id: "studio",
  rate_per_minute: 12.5,
  endpoint: "studio:50051",
  transport: "ready",
  compatibility: "compatible",
  sources: [],
  tasks: [
    { task: "semantic_image_embed", model: "m" },
    { task: "face_recognition", model: "f" },
  ],
};
const garage = { id: "garage", endpoint: "garage:50051", transport: "unavailable", compatibility: "pending", sources: [], tasks: [], error_code: "transport_unavailable" };

async function openSettings(nodes: object[], options: Options = {}) {
  const saved: unknown[] = [];
  const rebuilds: unknown[] = [];
  const ml = { semantic_enabled: true, video_semantic_enabled: true, face_enabled: true, ocr_enabled: true, bioclip_enabled: false };
  const llm = {
    agent_enabled: false,
    provider: "ollama",
    model_name: "qwen3",
    base_url: "http://ollama:11434",
    api_key_configured: false,
    supported_providers: [{ id: "ollama", api_key_required: false, base_url_required: true }],
  };
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    ...options,
    network: {
      ...signedIn,
      [`GET ${base}/api/v1/settings/system`]: () => ({ body: { llm, ml } }),
      [`PATCH ${base}/api/v1/settings/system`]: (request: { body?: string | null }) => {
        const change = JSON.parse(request.body ?? "{}");
        saved.push(change);
        Object.assign(ml, change.ml);
        Object.assign(llm, change.llm);
        return { body: { llm, ml } };
      },
      [`GET ${base}/api/v1/assets/indexing/stats*`]: {
        body: { photo_total: 10, video_total: 0, reindex_jobs: 0, tasks: { semantic: task(4, 10), video_semantic: task(0, 0), face: task(10, 10), ocr: task(2, 10), bioclip: task(0, 10) } },
      },
      // The studio offers no OCR, and an asset is read whole.
      [`GET ${base}/api/v1/admin/processing`]: () => ({
        body: { overview: { awaiting_node: ml.ocr_enabled || (nodes.length === 0 && (ml.semantic_enabled || ml.face_enabled)) ? 8 : 0 }, stages: [] },
      }),
      [`GET ${base}/api/v1/admin/lumen/runtime`]: { body: { discovery_state: "healthy", nodes } },
      [`POST ${base}/api/v1/assets/indexing/rebuild`]: (request: { body?: string | null }) => {
        rebuilds.push(JSON.parse(request.body ?? "{}"));
        return { body: { disabled_tasks: rebuilds.length === 1 ? ["ocr"] : [] } };
      },
    } as Options["network"],
  });
  await app.press("label:Settings");
  await app.press("label:AI");
  return { app, saved, rebuilds };
}

test("the page says what Lumi has read, which node is missing, and reads again", async () => {
  const { app, rebuilds } = await openSettings([studio, garage]);
  await app.waitFor("text:8 assets are waiting for Lumi nodes that offer everything turned on here.");
  await app.waitFor("text:garage cannot be reached");
  await app.waitFor("text:4 of 10");
  await app.waitFor("text:All 10");
  await app.waitFor("text:12.5 a minute");
  // OCR: no active node provides it.
  await app.waitFor("text:No connected node provides this.");

  await app.press("label:More actions for Image Semantic Analysis");
  await app.press("label:Reindex");
  await app.waitFor("text:Lumi will read the 6 assets it has not read yet.");
  await app.press("label:Start reindexing");
  await app.waitUntil(() => rebuilds.length === 1);
  await app.waitFor("text:These capabilities are turned off in the settings: OCR Text Recognition.");

  await app.press("label:More actions for Image Semantic Analysis");
  await app.press("label:Reindex");
  await app.press("label:Read every asset again, not only the missing ones");
  await app.waitFor("text:Lumi will read all 10 assets again.");
  await app.press("label:Start reindexing");
  await app.waitUntil(() => rebuilds.length === 2);
  expect(rebuilds).toEqual([
    { tasks: ["semantic"], missing_only: true },
    { tasks: ["semantic"], missing_only: false },
  ]);
});

test("a switch applies at once, and Lumi Agent's draft stays its own", async () => {
  const { app, saved } = await openSettings([]);
  await app.waitFor("text:8 assets are waiting for Lumi nodes that offer everything turned on here.");
  await app.waitFor("text:None connected.");

  // Nothing can read them again either.
  await app.press("label:More actions for OCR Text Recognition");
  expect(app.enabled("label:Reindex")).toBe(false);
  await app.keyboard.press("escape");

  await app.press("label:OCR Text Recognition");
  await app.waitUntil(() => saved.length === 1);
  await app.press("label:Image Semantic Analysis");
  await app.press("label:Person Recognition");
  await app.waitFor("text:Image Semantic Analysis is off. 4 of 10 assets are understood.");
  expect(saved).toEqual([{ ml: { ocr_enabled: false } }, { ml: { semantic_enabled: false } }, { ml: { face_enabled: false } }]);

  await app.type("label:Model name", "-next");
  await app.waitFor("text:You have unsaved changes.");
  await app.press("label:Save");
  await app.waitUntil(() => saved.length === 4);
  expect(saved[3]).toEqual({ llm: { agent_enabled: false, provider: "ollama", model_name: "qwen3-next", base_url: "http://ollama:11434" } });
});
