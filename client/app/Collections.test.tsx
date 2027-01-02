// Collections against stubbed facts: Utilities counts what the API knows and
// opens its views; Favourites and a classifier view are walls of their filter.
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

test("Utilities counts its views and opens them; Favourites and Documents are walls of their filter", async () => {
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
      [`GET ${base}/api/v1/duplicates/summary*`]: { body: { pending_groups: 3 } },
      [`GET ${base}/api/v1/share-links`]: {
        body: {
          items: [
            { share_id: "s1", status: "active" },
            { share_id: "s2", status: "revoked" },
          ],
        },
      },
      [`GET ${base}/api/v1/assets/tag-summaries*`]: (request: { url: string }) => {
        const q = new URL(request.url).searchParams.get("q");
        return { body: { tags: q === "document" ? [{ tag_name: "document", asset_count: 12 }] : [] } };
      },
      [`POST ${base}/api/v1/assets/list`]: (request: { body?: string | null }) => {
        const { filter } = JSON.parse(request.body ?? "{}");
        filters.push(JSON.stringify({ liked: filter.liked, tag_name: filter.tag_name, tag_source: filter.tag_source }));
        return { body: { items: [], limit: 50, offset: 0, total_visible: 0 } };
      },
      [`POST ${base}/api/v1/assets/timeline`]: { body: { buckets: [], total_visible: 0 } },
    },
  });
  await app.press("label:Utilities");
  await app.waitFor("text:3 sets");
  await app.waitFor("text:12 assets");
  await app.waitFor("text:1 link");
  await app.press("label:Documents");
  await app.waitUntil(() => filters.some((f) => f.includes("document")));
  expect(filters).toContain(JSON.stringify({ tag_name: "document", tag_source: "zeroshot" }));

  await app.press("label:Favourites");
  await app.waitUntil(() => filters.some((f) => f.includes("liked")));
  expect(filters).toContain(JSON.stringify({ liked: true }));
});

test("Insights shows the shooting statistics, each row with its count, the years newest first", async () => {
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
      [`GET ${base}/api/v1/stats/focal-length*`]: {
        body: {
          data: [
            { focal_length: 35, count: 7 },
            { focal_length: 85, count: 2 },
          ],
        },
      },
      [`GET ${base}/api/v1/stats/camera-lens*`]: { body: { data: [{ camera_model: "X100V", lens_model: "", count: 5 }] } },
      [`GET ${base}/api/v1/stats/time-distribution*`]: { body: { data: [{ value: 18, count: 4 }] } },
      [`GET ${base}/api/v1/stats/available-years*`]: {
        body: {
          years: [2025, 2024],
          counts: [
            { year: 2025, count: 7 },
            { year: 2024, count: 1 },
          ],
        },
      },
    },
  });
  await app.press("label:Utilities");
  await app.press("label:Insights");
  await app.waitFor("text:35 mm");
  await app.waitFor("text:85 mm");
  await app.waitFor("text:X100V");
  await app.waitFor("text:Unknown");
  await app.waitFor("text:6 PM");
  await app.waitFor("text:2025");
  const texts = app.texts();
  expect(texts.indexOf("2025")).toBeLessThan(texts.indexOf("2024"));
  expect(texts[texts.indexOf("2025") + 1]).toBe("7");
});

test("Tags and Folders open walls of their tag and folder", async () => {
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
      [`GET ${base}/api/v1/assets/tag-summaries*`]: {
        body: {
          tags: [
            { tag_id: 1, tag_name: "beach", source: "user", asset_count: 2 },
            { tag_id: 2, tag_name: "海滩", source: "zeroshot", asset_count: 5 },
          ],
        },
      },
      [`GET ${base}/api/v1/assets/folders*`]: (request: { url: string }) => {
        const path = new URL(request.url).searchParams.get("path");
        if (path === "2025/Trip") return { body: { parent_path: path, folders: [] } };
        return path
          ? { body: { parent_path: path, folders: [{ repository_id: "r1", repository_name: "Family", folder_path: "2025/Trip", display_name: "Trip", asset_count: 3, depth: 2 }] } }
          : { body: { parent_path: "", folders: [{ repository_id: "r1", repository_name: "Family", folder_path: "2025", display_name: "2025", asset_count: 9, depth: 1 }] } };
      },
      [`POST ${base}/api/v1/assets/list`]: (request: { body?: string | null }) => {
        const { filter } = JSON.parse(request.body ?? "{}");
        filters.push(JSON.stringify({ tag_name: filter.tag_name, tag_source: filter.tag_source, folder_path: filter.folder_path, folder_recursive: filter.folder_recursive }));
        return { body: { items: [], limit: 50, offset: 0, total_visible: 0 } };
      },
      [`POST ${base}/api/v1/assets/timeline`]: { body: { buckets: [], total_visible: 0 } },
    },
  });
  await app.press("label:Tags");
  await app.waitFor("text:AI");
  // web/'s order: most used first; the headers sort, a second press turns it.
  const first = () => {
    const texts = app.texts();
    return texts.indexOf("beach") < texts.indexOf("海滩") ? "beach" : "海滩";
  };
  expect(first()).toBe("海滩");
  await app.press("role:columnheader >> label:Tag");
  await app.waitUntil(() => first() === "beach");
  await app.press("role:columnheader >> label:Tag");
  await app.waitUntil(() => first() === "海滩");
  await app.press("role:columnheader >> label:Assets");
  expect(first()).toBe("海滩");
  await app.press("role:columnheader >> label:Assets");
  await app.waitUntil(() => first() === "beach");
  await app.press("label:海滩");
  await app.waitFor("text:Added by image analysis.");
  await app.waitUntil(() => filters.length > 0);
  expect(filters).toContain(JSON.stringify({ tag_name: "海滩", tag_source: "zeroshot" }));

  await app.press("label:Folders");
  await app.waitFor("text:Family");
  // web/'s tree: the chevron opens 2025's subfolders in place; Trip's has none.
  await app.press("label:Show subfolders of 2025");
  await app.waitFor("label:Hide subfolders of 2025");
  await app.press("label:Show subfolders of Trip");
  await app.waitFor("text:No subfolders.");
  await app.press("label:Hide subfolders of 2025");
  await app.waitFor("label:Show subfolders of 2025");
  expect(app.count("label:Trip")).toBe(0);
  await app.press("label:2025");
  // web/'s folder page lists its subfolders in the header's Subfolders menu.
  await app.press("label:Subfolders");
  await app.waitFor("label:Trip");
  await app.waitUntil(() => filters.some((f) => f.includes("folder_path")));
  expect(filters).toContain(JSON.stringify({ folder_path: "2025", folder_recursive: true }));
  await app.press("label:Trip");
  await app.waitUntil(() => filters.some((f) => f.includes("2025/Trip")));
});

test("Duplicates keeps one of a set after a confirmation, undoes it, and dismisses another", async () => {
  const calls: string[] = [];
  const id = (n: number) => `00000000-0000-4000-8000-00000000000${n}`;
  const member = (n: number) => ({
    asset: { asset_id: id(n), original_filename: `IMG_${n}.jpg`, width: 4000, height: 3000, mime_type: "image/jpeg" },
    file_size: 2048,
    role: "candidate",
    path: `2025/copy-${n}/IMG.jpg`,
  });
  type Set = { group_id: string; method: string; assets: ReturnType<typeof member>[]; asset_count: number; recoverable_bytes: number; status: string; can_undo?: boolean };
  let merged: Set[] = [];
  let refuseUndo = false;
  let pending: Set[] = [
    { group_id: "g1", method: "exact", assets: [member(1), member(2)], asset_count: 2, recoverable_bytes: 2048, status: "pending" },
    { group_id: "g2", method: "phash", assets: [member(3), member(4)], asset_count: 2, recoverable_bytes: 2048, status: "pending" },
  ];
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1200,
    network: {
      [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
      [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
      [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
      [`GET ${base}/api/v1/auth/me`]: me,
      [`GET ${base}/api/v1/auth/media-token`]: { body: { token: "mt1", expires_at: "2099-01-01T00:00:00Z" } },
      [`GET ${base}/api/v1/assets/*/thumbnail*`]: { status: 200, headers: { "content-type": "image/svg+xml" }, body: '<svg xmlns="http://www.w3.org/2000/svg" width="3" height="2"/>' },
      [`GET ${base}/api/v1/share-links`]: { body: { items: [] } },
      [`GET ${base}/api/v1/assets/tag-summaries*`]: { body: { tags: [] } },
      [`GET ${base}/api/v1/duplicates/summary*`]: () => ({ body: { pending_groups: pending.length, merged_groups: merged.length, dismissed_groups: 0, recoverable_bytes: 4096 } }),
      [`GET ${base}/api/v1/duplicates/groups*`]: (request: { url: string }) => ({ body: { groups: request.url.includes("status=merged") ? merged : pending } }),
      [`POST ${base}/api/v1/duplicates/groups/*/merge`]: (request: { url: string; body?: string | null }) => {
        calls.push(`merge ${request.url.split("/groups/")[1]} ${request.body}`);
        merged = pending.filter((g) => g.group_id === "g1").map((g) => ({ ...g, status: "merged", can_undo: true }));
        pending = pending.filter((g) => g.group_id !== "g1");
        return { body: { group_id: "g1", keeper_asset_id: id(1), merged_duplicates: [id(2)], recovered_bytes: 2048 } };
      },
      [`POST ${base}/api/v1/duplicates/groups/*/undo`]: (request: { url: string }) => {
        calls.push(`undo ${request.url.split("/groups/")[1]}`);
        if (refuseUndo) {
          merged = merged.map((g) => ({ ...g, can_undo: false }));
          return { status: 409, headers: { "content-type": "application/problem+json" }, body: { type: "about:blank", title: "Conflict", status: 409 } };
        }
        pending = [...merged.map((g) => ({ ...g, status: "pending", can_undo: false })), ...pending];
        merged = [];
        return { body: { message: "Duplicate merge undone" } };
      },
      [`POST ${base}/api/v1/duplicates/groups/*/dismiss`]: (request: { url: string }) => {
        calls.push(`dismiss ${request.url.split("/groups/")[1]}`);
        pending = pending.filter((g) => g.group_id !== "g2");
        return { body: {} };
      },
    },
  });
  await app.press("label:Utilities");
  await app.press("label:Duplicates");
  await app.waitFor("text:2 sets could free 4 KB.");
  await app.waitUntil(() => app.texts().includes("2025/copy-1/IMG.jpg") && app.texts().includes("2025/copy-2/IMG.jpg"));
  await app.press(`id:duplicate-candidate-${id(1)} >> label:Keep this one`);
  await app.waitFor("text:Move 1 asset to Trash?");
  expect(calls).toEqual([]);
  await app.press("role:alertdialog >> label:Move 1 asset to Trash");
  await app.waitUntil(() => calls.length === 1);
  expect(calls[0]).toBe(`merge g1/merge {"keeper_asset_id":"${id(1)}"}`);
  await app.waitFor("text:Kept one and moved 1 to Trash, freeing 2 KB.");
  // The message's Undo brings the set back.
  const merge = async () => {
    await app.press(`id:duplicate-candidate-${id(1)} >> label:Keep this one`);
    await app.press("role:alertdialog >> label:Move 1 asset to Trash");
  };
  await app.press("label:Undo");
  await app.waitUntil(() => calls.length === 2);
  expect(calls[1]).toBe("undo g1/undo");
  await app.waitFor("text:The merge was undone. The set is pending again.");
  await app.waitFor("text:2 sets could free 4 KB.");
  // So does Undo merge among the merged sets, later.
  await merge();
  await app.waitUntil(() => calls.length === 3);
  await app.press("label:Merged");
  await app.press("id:duplicate-set-g1 >> label:Undo merge");
  await app.waitUntil(() => calls.length === 4);
  await app.waitFor("text:No duplicates were found.");
  // A merge the Server can no longer undo offers none.
  await app.press("label:Pending");
  await app.waitFor(`id:duplicate-candidate-${id(1)}`);
  await merge();
  await app.waitUntil(() => calls.length === 5);
  await app.press("label:Merged");
  refuseUndo = true;
  await app.press("id:duplicate-set-g1 >> label:Undo merge");
  await app.waitFor("text:The merge could not be undone. Its photos have changed, or a later merge of one of them comes first.");
  await app.waitUntil(() => calls.length === 6 && app.count("label:Undo merge") === 0);
  await app.waitFor("id:duplicate-set-g1");
  await app.press("label:Pending");
  await app.press("id:duplicate-set-g2 >> label:Dismiss set");
  await app.waitUntil(() => calls.length === 7);
  expect(calls[6]).toBe("dismiss g2/dismiss");
  await app.waitFor("text:No duplicates were found.");
});

// Stale answers: the scope moves while the previous scope's load is still
// out; that answer, held until the newer one shows, must never replace it.
const signedIn = {
  [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
  [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
  [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
  [`GET ${base}/api/v1/auth/me`]: me,
  [`GET ${base}/api/v1/auth/media-token`]: { body: { token: "mt1", expires_at: "2099-01-01T00:00:00Z" } },
  [`GET ${base}/api/v1/storage/targets`]: {
    body: {
      targets: [
        { id: "repo-p", name: "primary", role: "primary" },
        { id: "repo-f", name: "Family", role: "regular" },
      ],
    },
  },
  [`POST ${base}/api/v1/assets/list`]: { body: { items: [], limit: 50, offset: 0, total_visible: 0 } },
  [`POST ${base}/api/v1/assets/timeline`]: { body: { buckets: [], total_visible: 0 } },
};
/** How late the older scope's answer lands: a step does not wait for a
 * delayed stub (only `waitFor` does), so the scope changes meanwhile. */
const STALE_MS = 1500;

test("Folders keeps the newer scope's folders when the older scope's answer lands last", async () => {
  const folder = (repository: string, name: string) => ({ repository_id: repository, repository_name: repository, folder_path: name.toLowerCase(), display_name: name, asset_count: 1, depth: 1 });
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      ...signedIn,
      [`GET ${base}/api/v1/assets/folders*`]: (request: { url: string }) =>
        new URL(request.url).searchParams.get("repository_id") === "repo-f"
          ? { body: { parent_path: "", folders: [folder("repo-f", "Fresh folder")] } }
          : { body: { parent_path: "", folders: [folder("repo-p", "Stale folder")] }, delay: STALE_MS },
    },
  });
  await app.press("label:Folders");
  await app.waitFor("label:Repository scope");
  await app.press("label:Repository scope");
  await app.press("label:Family");
  await app.waitFor("text:Fresh folder");
  await app.wait(STALE_MS + 500);
  expect(app.count("text:Stale folder")).toBe(0);
  expect(app.shows("text:Fresh folder")).toBe(true);
});

test("Insights keeps the newer scope's figures when the older scope's answer lands last", async () => {
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      ...signedIn,
      [`GET ${base}/api/v1/stats/focal-length*`]: (request: { url: string }) =>
        new URL(request.url).searchParams.get("repository_id") === "repo-f"
          ? { body: { data: [{ focal_length: 50, count: 3 }] } }
          : { body: { data: [{ focal_length: 35, count: 7 }] }, delay: STALE_MS },
      [`GET ${base}/api/v1/stats/camera-lens*`]: { body: { data: [] } },
      [`GET ${base}/api/v1/stats/time-distribution*`]: { body: { data: [] } },
      [`GET ${base}/api/v1/stats/available-years*`]: { body: { years: [], counts: [] } },
    },
  });
  await app.press("label:Utilities");
  await app.press("label:Insights");
  await app.waitFor("label:Repository scope");
  await app.press("label:Repository scope");
  await app.press("label:Family");
  await app.waitFor("text:50 mm");
  await app.wait(STALE_MS + 500);
  expect(app.count("text:35 mm")).toBe(0);
  expect(app.shows("text:50 mm")).toBe(true);
});

// A tag's and a classifier's header count (useTagAssetCount), on the real
// TagPage: neither page can move the scope, so the fixture does.
test("a tag's count keeps the newer scope's answer when the older scope's lands last", async () => {
  const app = await open("./TagCount.fixture.tsx", {
    platform: "web",
    width: 1400,
    height: 900,
    network: {
      ...signedIn,
      [`GET ${base}/api/v1/assets/tag-summaries*`]: (request: { url: string }) => {
        const fresh = new URL(request.url).searchParams.get("repository_id") === "repo-f";
        return { body: { tags: [{ tag_name: "beach", source: "user", asset_count: fresh ? 314 : 271 }] }, delay: fresh ? 0 : STALE_MS };
      },
    },
  });
  await app.waitFor("label:Family scope");
  await app.press("label:Family scope");
  await app.waitFor("text:314");
  await app.wait(STALE_MS + 500);
  expect(app.count("text:271")).toBe(0);
  expect(app.shows("text:314")).toBe(true);
});

test("Edited lists the Server's Studio edits, the next page as the end nears", async () => {
  const asked: string[] = [];
  const edit = (n: number) => ({ asset_id: `00000000-0000-4000-8000-00000000000${n}`, original_filename: `IMG_${n}.jpg`, edited_at: "2026-01-01T00:00:00Z" });
  let fail = true;
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      ...signedIn,
      [`GET ${base}/api/v1/assets/*/thumbnail*`]: { status: 200, headers: { "content-type": "image/svg+xml" }, body: '<svg xmlns="http://www.w3.org/2000/svg" width="3" height="2"/>' },
      [`GET ${base}/api/v1/assets/edited*`]: (request: { url: string }) => {
        const query = new URL(request.url, "http://test").searchParams;
        asked.push(`${query.get("offset")}+${query.get("limit")}`);
        if (query.get("limit") === "1") return { body: { assets: [edit(1)], total: 3, limit: 1, offset: 0 } };
        if (fail) {
          fail = false;
          return { status: 500, body: {} };
        }
        return { body: { assets: query.get("offset") === "0" ? [edit(1), edit(2)] : [edit(3)], total: 3, limit: 60, offset: Number(query.get("offset")) } };
      },
    },
  });
  await app.press("label:Utilities");
  await app.waitFor("text:3 assets");
  await app.press("label:Edited");
  await app.press("label:Retry");
  await app.waitFor("label:IMG_1.jpg");
  await app.waitFor("label:IMG_3.jpg");
  expect(asked).toEqual(["0+1", "0+60", "0+60", "2+60"]);
});
