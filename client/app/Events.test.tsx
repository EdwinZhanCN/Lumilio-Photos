// Events against stubbed facts: the index opens an Event; its page heads a
// <header> banner with the title, renames it, and shares a snapshot.
import { expect, open, test } from "nsh/test";
import { eventDateRange } from "../src/features/events/model";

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
  [`GET ${base}/api/v1/assets/*/thumbnail*`]: { status: 200, headers: { "content-type": "image/svg+xml" }, body: '<svg xmlns="http://www.w3.org/2000/svg" width="3" height="2"/>' },
  [`POST ${base}/api/v1/assets/timeline`]: { body: { buckets: [{ month: "2025-06", count: 1, offset: 0 }], total_visible: 1 } },
};
const id1 = "00000000-0000-4000-8000-000000000001";
const photo = {
  id: `media:${id1}`,
  type: "media_item",
  media_item: {
    media_item_id: id1,
    media_kind: "photo",
    composition: { component_count: 1, has_raw: false, has_jpeg: true, has_live_video: false },
    primary_asset: {
      asset_id: id1,
      content_id: id1,
      type: "PHOTO",
      original_filename: "IMG_1.jpg",
      taken_time: "2025-06-12T10:00:00Z",
      width: 3,
      height: 2,
      mime_type: "image/jpeg",
      file_size: 1,
      status: { state: "completed" },
    },
  },
};
// 12–14 June 2025, in microseconds as the Server sends them.
const june = { start_at: Date.UTC(2025, 5, 12, 10) * 1000, end_at: Date.UTC(2025, 5, 14, 10) * 1000, timezone: "UTC" };
// The dates as the app's engine writes them: formatRange in a browser
// ("June 12 – 14, 2025"), the dash fallback where it is missing. The test runs
// on its own engine, so it looks for either.
const fallback = eventDateRange(june, "en");
const ranged = new Intl.DateTimeFormat("en", { day: "numeric", month: "long", year: "numeric", timeZone: "UTC" }) as Intl.DateTimeFormat & { formatRange?: (a: Date, b: Date) => string };
const candidates = [fallback, "June 12 – 14, 2025", ranged.formatRange?.(new Date(june.start_at / 1000), new Date(june.end_at / 1000)) ?? fallback];

test("an Event opens from the index, is renamed and shared", async () => {
  const calls: string[] = [];
  let titleOverride: string | undefined;
  const event = () => ({
    event_id: "ev1",
    algorithm_version: "1",
    canonical_media_count: 1,
    displayable_count: 1,
    media_count: 1,
    projected_media_count: 1,
    is_hidden: false,
    pending_rebuild: false,
    ...june,
    title_override: titleOverride,
    frame_asset_ids: [1, 2, 3, 4].map((n) => `00000000-0000-4000-8000-00000000000${n}`),
    place_names: ["Grindelwald", "Wengen"],
  });
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      ...signedIn,
      [`GET ${base}/api/v1/events/ev1/route`]: () => {
        calls.push("route ev1");
        return {
          body: {
            points: [
              { latitude: 46.5, longitude: 7.9 },
              { latitude: 46.6, longitude: 8.0 },
            ],
          },
        };
      },
      [`GET ${base}/api/v1/events/ev1*`]: () => ({ body: event() }),
      [`GET ${base}/api/v1/events*`]: () => ({ body: { events: [event()] } }),
      [`PATCH ${base}/api/v1/events/ev1`]: (request: { body?: string | null }) => {
        calls.push(`patch ${request.body}`);
        titleOverride = JSON.parse(request.body ?? "{}").title_override;
        return { body: { event: event() } };
      },
      [`POST ${base}/api/v1/events/ev1/share`]: (request: { body?: string | null }) => {
        calls.push(`share ${request.body}`);
        return { body: { share_id: "s1", token: "tok", asset_count: 1, title: "Lake trip", expires_at: "2099-01-01T00:00:00Z" } };
      },
      [`POST ${base}/api/v1/assets/list`]: (request: { body?: string | null }) => {
        calls.push(`list ${JSON.parse(request.body ?? "{}").filter.event_id}`);
        return { body: { items: [photo], limit: 50, offset: 0, total_visible: 1 } };
      },
    },
  });
  await app.press("label:Events");
  await app.waitUntil(() => candidates.some((text) => app.count(`label:${text}`) > 0));
  const dates = candidates.find((text) => app.count(`label:${text}`) > 0)!;
  // Its tile is a contact sheet of one large frame and three small ones, over where it was.
  await app.waitFor("text:Grindelwald, Wengen");
  type Node = ReturnType<typeof app.layoutTree>[number];
  const images = (nodes: Node[]): Node[] => nodes.flatMap((node) => [...(node.type === "image" ? [node] : []), ...images(node.children)]);
  const find = (nodes: Node[]): Node | undefined => nodes.map((node) => (node.testID === "contact-sheet" ? node : find(node.children))).find(Boolean);
  try {
    const sheet = find(app.layoutTree())!;
    expect(images([sheet]).map(({ frame }) => Math.round((frame.width / sheet.frame.width) * 4))).toEqual([3, 1, 1, 1]);
  } catch (error) {
    // --target web has no layout tree; the headless run holds the geometry.
    if ((error as { code?: string }).code !== "ERR_NSH_TEST_UNSUPPORTED") throw error;
  }
  await app.press(`label:${dates}`);
  await app.waitFor("label:Photo: IMG_1.jpg");
  // The page says where it was too.
  await app.waitFor("text:Grindelwald, Wengen");
  expect(calls).toContain("list ev1");
  // Two located photos make a route.
  await app.waitFor("label:The route of this Event, in the order it was photographed.");
  expect(calls).toContain("route ev1");
  // The title heads the page's banner, as web/'s PageHeader does.
  const banner = JSON.stringify(app.accessibility());
  expect(banner.includes(dates)).toBe(true);

  await app.press("label:More actions");
  await app.press("label:Edit name and visibility");
  await app.type("label:Name", "Lake trip");
  await app.press("label:Save");
  await app.waitUntil(() => calls.some((call) => call.startsWith("patch")));
  expect(calls.find((call) => call.startsWith("patch"))).toBe('patch {"title_override":"Lake trip"}');
  await app.waitFor("text:Lake trip");
  await app.waitFor(`text:${dates}`);

  await app.press("label:More actions");
  await app.press("label:Share");
  expect(app.value("role:dialog >> label:Title")).toBe("Lake trip");
  await app.press("label:Create link");
  await app.waitFor("text:Link created");
  const shared = JSON.parse(calls.find((call) => call.startsWith("share"))!.slice(6));
  expect(shared).toEqual({ title: "Lake trip", expires_in_days: 30, allow_download: false, include_originals: false });
});

test("an Event's corrections: split before, remove, merge another in, and add assets", async () => {
  const calls: string[] = [];
  const ev = (id: string, title: string) => ({
    event_id: id,
    algorithm_version: "1",
    canonical_media_count: 1,
    displayable_count: 1,
    media_count: 1,
    projected_media_count: 1,
    is_hidden: false,
    pending_rebuild: false,
    ...june,
    title_override: title,
  });
  const other = (n: number) => ({
    ...photo,
    id: `media:m${n}`,
    media_item: { ...photo.media_item, media_item_id: `m${n}`, primary_asset: { ...photo.media_item.primary_asset, asset_id: `a${n}`, original_filename: `IMG_${n}.jpg` } },
  });
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      ...signedIn,
      [`GET ${base}/api/v1/events/ev1*`]: { body: ev("ev1", "Lake") },
      [`GET ${base}/api/v1/events*`]: { body: { events: [ev("ev1", "Lake"), ev("ev2", "Hike")], total: 84 } },
      [`POST ${base}/api/v1/assets/list`]: (request: { body?: string | null }) => {
        const { filter } = JSON.parse(request.body ?? "{}");
        if (filter.location) return { body: { items: [], limit: 200, offset: 0, total_visible: 0 } };
        // The Event's wall holds IMG_1; the library (the Add assets picker) holds IMG_7.
        return { body: { items: filter.event_id ? [photo] : [other(7)], limit: 50, offset: 0, total_visible: 1 } };
      },
      [`POST ${base}/api/v1/events/ev1/split`]: (request: { body?: string | null }) => {
        calls.push(`split ${request.body}`);
        return { body: { event: ev("ev1", "Lake") } };
      },
      [`DELETE ${base}/api/v1/events/ev1/members/*`]: (request: { url: string }) => {
        calls.push(`remove ${request.url.split("/members/")[1]}`);
        return { body: { event: ev("ev1", "Lake") } };
      },
      [`POST ${base}/api/v1/events/merge`]: (request: { body?: string | null }) => {
        calls.push(`merge ${request.body}`);
        return { body: { event: ev("ev1", "Lake") } };
      },
      [`POST ${base}/api/v1/events/ev1/members`]: (request: { body?: string | null }) => {
        calls.push(`add ${request.body}`);
        return { body: { event: ev("ev1", "Lake") } };
      },
    },
  });
  await app.press("label:Events");
  // All of them, not the page that is loaded.
  await app.waitFor("text:84");
  await app.press("label:Lake");
  await app.waitFor("label:Photo: IMG_1.jpg");

  await app.press("label:Select");
  await app.press("label:Photo: IMG_1.jpg");
  await app.press("label:Actions");
  await app.press("label:Split before selected");
  await app.waitFor("text:A new Event will begin at the selected asset. The original files remain unchanged.");
  await app.press("role:alertdialog >> label:Split before selected");
  await app.waitUntil(() => calls.length === 1);
  expect(calls[0]).toBe(`split {"before_media_item_id":"${id1}"}`);

  await app.press("label:Select");
  await app.press("label:Photo: IMG_1.jpg");
  await app.press("label:Actions");
  await app.press("label:Remove from Event");
  await app.press("role:alertdialog >> label:Remove from Event");
  await app.waitUntil(() => calls.length === 2);
  expect(calls[1]).toBe(`remove ${id1}`);

  await app.press("label:More actions");
  await app.press("label:Merge Events");
  await app.press("label:Hike");
  await app.press("label:Review merge");
  await app.waitFor("text:Merge 1 Event into Lake?");
  await app.press("role:alertdialog >> label:Merge Events");
  await app.waitUntil(() => calls.length === 3);
  expect(calls[2]).toBe('merge {"event_ids":["ev1","ev2"],"survivor_event_id":"ev1"}');

  await app.press("label:Add assets");
  await app.press("role:dialog >> label:Photo: IMG_7.jpg");
  await app.press("label:Add selected assets");
  await app.waitUntil(() => calls.length === 4);
  expect(calls[3]).toBe('add {"asset_ids":["a7"]}');
});
