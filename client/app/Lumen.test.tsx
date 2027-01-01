// Lumi Intelligence against stubbed facts: the foot's sentence from the
// coverage and the nodes, an unavailable node under Needs attention, and
// Reindex reading only the missing assets unless asked for all of them.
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
const me = { body: { user_id: 1, username: "admin", display_name: "", role: "admin", permissions: [], is_active: true, created_at: "", updated_at: "" } };
const task = (indexed: number, total: number) => ({ indexed_count: indexed, total_count: total, coverage: total ? indexed / total : 0 });

test("Lumi Intelligence states what Lumi has read and reindexes a capability", async () => {
  const rebuilds: string[] = [];
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
      [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
      [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
      [`GET ${base}/api/v1/auth/me`]: me,
      [`POST ${base}/api/v1/assets/list`]: { body: { items: [], limit: 50, offset: 0, total_visible: 0 } },
      [`GET ${base}/api/v1/assets/indexing/stats*`]: {
        body: { photo_total: 10, video_total: 0, reindex_jobs: 0, tasks: { semantic: task(4, 10), video_semantic: task(0, 0), face: task(10, 10), ocr: task(2, 10), bioclip: task(0, 10) } },
      },
      [`GET ${base}/api/v1/admin/lumen/runtime`]: {
        body: {
          discovery_state: "healthy",
          nodes: [
            {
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
            },
            { id: "garage", endpoint: "garage:50051", transport: "unavailable", compatibility: "pending", sources: [], tasks: [], error_code: "transport_unavailable" },
          ],
        },
      },
      [`POST ${base}/api/v1/assets/indexing/rebuild`]: (request: { body?: string | null }) => {
        rebuilds.push(request.body ?? "");
        return { body: { disabled_tasks: rebuilds.length === 1 ? ["ocr"] : [] } };
      },
    },
  });
  await app.press("label:Lumi Intelligence");
  await app.waitFor("text:Lumi is reading. 4 of 10 assets are understood.");
  await app.waitFor("text:The map itself needs positions the Server does not provide yet.");
  await app.waitFor("text:garage is unavailable.");
  await app.waitFor("text:4 of 10");
  await app.waitFor("text:12.5 a minute");
  // OCR: no active node provides it.
  await app.waitFor("text:No connected node provides this.");

  await app.press("label:Reindex Image Semantic Analysis");
  await app.waitFor("text:Lumi will read the 6 assets it has not read yet.");
  await app.press("label:Start reindexing");
  await app.waitUntil(() => rebuilds.length === 1);
  expect(JSON.parse(rebuilds[0])).toEqual({ tasks: ["semantic"], missing_only: true });
  await app.waitFor("text:These capabilities are turned off in the settings: OCR Text Recognition.");

  await app.press("label:Reindex Image Semantic Analysis");
  await app.press("label:Read every asset again, not only the missing ones");
  await app.waitFor("text:Lumi will read all 10 assets again.");
  await app.press("label:Start reindexing");
  await app.waitUntil(() => rebuilds.length === 2);
  expect(JSON.parse(rebuilds[1])).toEqual({ tasks: ["semantic"], missing_only: false });
});
