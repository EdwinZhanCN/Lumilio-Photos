// People against stubbed facts: the index opens a person, whose header names
// them and merges another person into them after a search, a check and a
// confirmation.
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
const person = (id: number, name: string, extra: Record<string, unknown> = {}) => ({
  person_id: id,
  name,
  asset_count: 3,
  member_count: 3,
  has_cover: false,
  is_confirmed: true,
  is_hidden: false,
  created_at: "",
  updated_at: "",
  ...extra,
});

test("a person is merged with another after a search, a check and a confirmation", async () => {
  const calls: string[] = [];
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
      [`POST ${base}/api/v1/assets/list`]: (request: { body?: string | null }) => {
        calls.push(`list ${JSON.parse(request.body ?? "{}").filter.person_id}`);
        return { body: { items: [], limit: 50, offset: 0, total_visible: 0 } };
      },
      [`POST ${base}/api/v1/assets/timeline`]: { body: { buckets: [], total_visible: 0 } },
      [`GET ${base}/api/v1/people/7/faces*`]: {
        body: {
          faces: [
            { face_id: 1, asset_id: "a", confidence: 0.9, has_crop: false, is_representative: true },
            { face_id: 2, asset_id: "b", confidence: 0.8, has_crop: false, is_representative: false },
          ],
        },
      },
      [`PUT ${base}/api/v1/people/7/cover`]: (request: { body?: string | null }) => {
        calls.push(`cover ${request.body}`);
        return { body: person(7, "Ana") };
      },
      [`POST ${base}/api/v1/people/7/faces/*/move`]: (request: { url: string; body?: string | null }) => {
        calls.push(`move ${request.url.split("/faces/")[1]} ${request.body}`);
        return { body: {} };
      },
      [`GET ${base}/api/v1/people/7*`]: { body: person(7, "Ana") },
      [`GET ${base}/api/v1/people*`]: { body: { people: [person(7, "Ana"), person(8, "Ben"), person(9, "Cleo")] } },
      [`POST ${base}/api/v1/people/7/merge`]: (request: { body?: string | null }) => {
        calls.push(`merge ${request.body}`);
        return { body: person(7, "Ana", { asset_count: 6 }) };
      },
    },
  });
  // People → the person, as web/ reaches them.
  await app.press("label:People");
  await app.waitFor("text:3 assets");
  await app.press("label:Ana");
  await app.waitFor("label:Review faces");
  // web/'s header edits the name in place (InlineEdit named Name), showing it until pressed.
  await app.waitFor("label:Name >> text:Ana");
  expect(calls).toContain("list 7");

  await app.press("label:Review faces");
  await app.waitFor("text:2 faces");
  await app.press("label:Face 2");
  await app.press("label:Set as cover");
  await app.waitUntil(() => calls.some((call) => call.startsWith("cover")));
  expect(calls.find((call) => call.startsWith("cover"))).toBe('cover {"face_id":2}');
  await app.press("label:Face 2");
  await app.press("label:Move to another person");
  await app.press("label:Ben");
  await app.press("label:Move faces");
  await app.waitUntil(() => calls.some((call) => call.startsWith("move")));
  expect(calls.find((call) => call.startsWith("move"))).toBe('move 2/move {"target_person_id":8}');
  await app.press("role:dialog >> label:Close >> nth=0");

  await app.press("label:More actions");
  await app.press("label:Merge people");
  await app.waitFor("label:Ben");
  await app.type("label:Search people", "cle");
  await app.waitUntil(() => app.count("label:Ben") === 0);
  expect(app.enabled("label:Review merge")).toBe(false);
  await app.press("label:Cleo");
  await app.press("label:Review merge");
  await app.waitFor("text:Merge 1 person into Ana?");
  expect(calls.some((call) => call.startsWith("merge"))).toBe(false);
  await app.press("role:alertdialog >> label:Merge");
  await app.waitUntil(() => calls.some((call) => call.startsWith("merge")));
  expect(calls.find((call) => call.startsWith("merge"))).toBe('merge {"source_person_ids":[9]}');
  await app.waitFor("text:People merged");
});

test("with nobody recognised and Person Recognition unavailable, People says so and links to Processing", async () => {
  const network = (available: boolean) => ({
    [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
    [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
    [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
    [`GET ${base}/api/v1/auth/me`]: me,
    [`GET ${base}/api/v1/auth/media-token`]: { body: { token: "mt1", expires_at: "2099-01-01T00:00:00Z" } },
    [`GET ${base}/api/v1/capabilities`]: { body: { ml: { tasks: { face_recognition: { available } } } } },
    [`GET ${base}/api/v1/people*`]: { body: { people: [], total: 0 } },
  });
  const off = await openApp({ platform: "web", width: 1400, height: 1000, network: network(false) });
  await off.press("label:People");
  await off.waitFor("text:Person Recognition is not running, so no one has been recognized yet.");
  expect(off.count("role:alert")).toBe(0);
  await off.press("label:Open Processing");
  await off.waitFor("label:Processing");

  // With the capability working, the page says nobody is recognised yet.
  const on = await openApp({ platform: "web", width: 1400, height: 1000, network: network(true) });
  await on.press("label:People");
  await on.waitFor("text:No people yet");
  expect(on.count("text:People are not available")).toBe(0);
});

test("People pages by 24 as the end nears and shows the total", async () => {
  const offsets: string[] = [];
  // 870 px: four columns of people, so the first 24 are six rows, taller than
  // two of the page's viewports; the next page waits for a scroll.
  const app = await openApp({
    platform: "web",
    width: 870,
    height: 600,
    network: {
      [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
      [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
      [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
      [`GET ${base}/api/v1/auth/me`]: me,
      [`GET ${base}/api/v1/auth/media-token`]: { body: { token: "mt1", expires_at: "2099-01-01T00:00:00Z" } },
      [`GET ${base}/api/v1/people*`]: (request: { url: string }) => {
        const limit = Number(new URL(request.url).searchParams.get("limit"));
        const offset = Number(new URL(request.url).searchParams.get("offset"));
        offsets.push(`${offset}+${limit}`);
        return { body: { people: Array.from({ length: 30 }, (_, i) => person(i + 1, `P${i + 1}`)).slice(offset, offset + limit), total: 30 } };
      },
    },
  });
  await app.press("label:People");
  await app.waitFor("label:P1");
  await app.waitFor("text:30");
  expect(app.count("label:P25")).toBe(0);
  expect(offsets).toEqual(["0+24"]);
  // No button: scrolling to the end asks for the next 24 by itself.
  expect(app.count("label:Load more")).toBe(0);
  await app.scroll("id:people-grid", 5000);
  await app.waitUntil(() => offsets.length === 2);
  await app.scroll("id:people-grid", 5000);
  await app.waitFor("label:P30");
  // All 30 are in, the end shown: nothing more is asked for.
  await app.wait(500);
  expect(offsets).toEqual(["0+24", "24+24"]);
});
