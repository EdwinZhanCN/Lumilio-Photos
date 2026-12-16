// Places against stubbed facts: named places open their assets (place_key).
// The Map's WebView is exercised by the packaged-site probe.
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

test("a named place opens its assets", async () => {
  const filters: string[] = [];
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
      [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
      [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
      [`GET ${base}/api/v1/auth/me`]: me,
      [`GET ${base}/api/v1/auth/media-token`]: { body: { token: "mt1", expires_at: "2099-01-01T00:00:00Z" } },
      [`GET ${base}/api/v1/locations/places*`]: {
        body: { places: [{ place_key: "kyoto", name: "Kyoto", region: "Kyoto Prefecture", country: "Japan", asset_count: 4, centroid_latitude: 35, centroid_longitude: 135.7 }], total: 1 },
      },
      [`POST ${base}/api/v1/assets/list`]: (request: { body?: string | null }) => {
        filters.push(JSON.stringify(JSON.parse(request.body ?? "{}").filter.place_key));
        return { body: { items: [], limit: 50, offset: 0, total_visible: 0 } };
      },
      [`POST ${base}/api/v1/assets/timeline`]: { body: { buckets: [], total_visible: 0 } },
    },
  });
  await app.press("label:Places");
  await app.waitFor("text:Kyoto Prefecture, Japan");
  await app.waitFor("text:4 assets");
  await app.press("label:Kyoto");
  await app.waitFor("label:Show on map");
  await app.waitUntil(() => filters.length > 0);
  expect(filters).toContain('"kyoto"');
});
