// The Storage page against stubbed facts: tables per Storage Location, the
// Add Repository wizard's requests, Scan now from a row, and the row's other
// commands with the Missing view.
import { expect, open, test } from "nsh/test";

const base = "*";
const me = { body: { user_id: 1, username: "admin", display_name: "", role: "admin", permissions: [], is_active: true, created_at: "", updated_at: "" } };
const repository = (id: string, name: string, role: "primary" | "regular", assets: number) => ({
  id,
  name,
  role,
  storage_location_id: "loc-default",
  asset_count: assets,
  activity: "idle",
  reachability: "active",
  actions: ["verify", "rename"],
  unavailable_actions: [],
  missing_count: 0,
  trash_count: 0,
  trash_bytes: 0,
  trash_held_count: 0,
  recovery_item_count: 0,
  last_scan_at: undefined as string | undefined,
  write_policy: { upload: { allowed: true, reasons: [] }, ingest: { allowed: true, reasons: [] } },
});

test("Storage lists Repositories by location, adds one through the wizard, and scans from a row", async () => {
  const posts: string[] = [];
  let repositories = [repository("repo-p", "primary", "primary", 12)];
  const handlers = { "locks.acquire": "1", "locks.release": null };
  const options = {
    platform: "web" as const,
    width: 1400,
    height: 1000,
    network: {
      [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
      [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
      [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
      [`GET ${base}/api/v1/auth/me`]: me,
      [`POST ${base}/api/v1/assets/list`]: { body: { items: [], limit: 50, offset: 0, total_visible: 0 } },
      [`GET ${base}/api/v1/storage/view`]: () => ({
        body: {
          observed_at: "2025-03-10T10:00:00Z",
          capacity_groups: [],
          storage_locations: [
            { id: "loc-default", name: "storage", kind: "default", can_remove: false, files_preserved: false, repository_count: repositories.length, actions: [], unavailable_actions: [] },
          ],
          repositories,
        },
      }),
      [`POST ${base}/api/v1/storage/assessments`]: (request: { body?: string | null }) => {
        posts.push(`assess ${request.body}`);
        return { body: { intent: "create_repository", can_create: true, directory_name: "Family", marker_state: "absent", risks: [], token: "tok" } };
      },
      [`POST ${base}/api/v1/storage/repositories`]: (request: { body?: string | null }) => {
        posts.push(`create ${request.body}`);
        repositories = [...repositories, repository("repo-f", "Family", "regular", 0)];
        return { body: { repository: { id: "repo-f", name: "Family", role: "regular", is_primary: false, path: "/data/storage/Family" } } };
      },
      [`POST ${base}/api/v1/storage/repositories/*/verifications`]: (request: { url: string }) => {
        posts.push(`scan ${request.url.split("/repositories/")[1]}`);
        return { body: { operation_id: "op1", repository_id: "repo-f", coalesced: false, inserted: true, mode: "manual", status: "queued" } };
      },
    },
  };
  let app;
  try {
    app = await open("./App.tsx", { ...options, host: { handlers } });
  } catch (error) {
    if ((error as { code?: string }).code !== "ERR_NSH_TEST_UNSUPPORTED") throw error;
    app = await open("./App.tsx", options);
  }
  // Settings → Storage, as web/ reaches it (admins only).
  await app.press("label:Settings");
  await app.press("label:Storage");
  await app.waitFor("text:Default Storage Location");
  await app.waitFor("text:Primary Repository");
  await app.waitFor("text:12");
  await app.waitFor("text:Never");

  await app.press("label:Add Repository");
  await app.type("label:Repository name", "Family");
  await app.press("label:Next");
  await app.waitFor("text:Step 2 of 4");
  await app.waitFor("text:Choose a Storage Location");
  expect(String(app.accessibility("role:dialog >> label:Default Storage Location")?.checked)).toBe("true");
  await app.press("label:Next");
  await app.press("label:Next");
  await app.waitUntil(() => posts.length === 1);
  await app.press("label:Create Repository");
  await app.waitFor("text:Family was added.");
  expect(JSON.parse(posts[0].slice("assess ".length))).toEqual({ intent: "create_repository", storage_location_id: "loc-default", directory_name: "Family" });
  expect(JSON.parse(posts[1].slice("create ".length))).toMatchObject({
    name: "Family",
    directory_name: "Family",
    storage_location_id: "loc-default",
    storage_strategy: "date",
    assessment_token: "tok",
  });

  await app.waitFor("id:repository-row-repo-f");
  // web/'s RepositoryRowAction: Scan (storagePanel.actionName.verify, as
  // web/'s spec names it) is the row's visible action; Scan now is the menu's.
  await app.press("id:repository-row-repo-f >> label:Scan");
  await app.waitUntil(() => posts.length === 3);
  await app.waitFor("text:Scan queued for Family. You can keep using Lumilio while it runs.");
  expect(posts[2]).toBe("scan repo-f/verifications");
});

test("a row's commands: Review missing opens the Missing view, which removes them; Detect stacks, Rebuild location and Empty trash run from the menu", async () => {
  const posts: string[] = [];
  let lists: string[] = [];
  const family = { ...repository("repo-f", "Family", "regular", 4), missing_count: 2, last_scan_at: new Date(Date.now() - 2 * 3_600_000).toISOString() };
  const missing = (n: number) => {
    const id = `00000000-0000-4000-8000-00000000000${n}`;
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
          original_filename: `GONE_${n}.jpg`,
          mime_type: "image/jpeg",
          status: { state: "completed" },
          taken_time: "2025-03-10T10:00:00Z",
          width: 3,
          height: 2,
          lifecycle_state: "missing",
        },
      },
    };
  };
  const options = {
    platform: "web" as const,
    width: 1400,
    height: 1000,
    network: {
      [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
      [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
      [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
      [`GET ${base}/api/v1/auth/me`]: me,
      [`POST ${base}/api/v1/assets/list`]: (request: { body?: string | null }) => {
        const filter = JSON.parse(request.body ?? "{}").filter ?? {};
        lists = [...lists, JSON.stringify({ lifecycle_state: filter.lifecycle_state, repository_id: filter.repository_id })];
        const items = filter.lifecycle_state === "missing" ? [missing(1), missing(2)] : [];
        return { body: { items, limit: 50, offset: 0, total_visible: items.length } };
      },
      [`POST ${base}/api/v1/assets/timeline`]: { body: { buckets: [], total_visible: 0 } },
      [`GET ${base}/api/v1/storage/view`]: {
        body: {
          observed_at: "2025-03-10T10:00:00Z",
          capacity_groups: [
            { id: "0", grouping_known: true, capacity_known: true, total_bytes: 10 * 1024 ** 3, available_bytes: 8 * 1024 ** 3 },
            { id: "1", grouping_known: true, capacity_known: true, total_bytes: 4 * 1024 ** 3, available_bytes: 1024 ** 3 },
          ],
          storage_locations: [
            {
              id: "loc-default",
              name: "storage",
              kind: "default",
              path: "/data/storage",
              reachability: "active",
              capacity_group_id: "0",
              can_remove: false,
              files_preserved: false,
              repository_count: 1,
              actions: [],
              unavailable_actions: [],
            },
            {
              id: "loc-ext",
              name: "Backup",
              kind: "external",
              path: "/mnt/backup",
              reachability: "active",
              capacity_group_id: "1",
              can_remove: true,
              files_preserved: false,
              repository_count: 0,
              actions: [],
              unavailable_actions: [],
            },
          ],
          repositories: [family],
        },
      },
      [`GET ${base}/api/v1/storage/repositories/repo-f/verifications`]: {
        body: {
          scans: [
            {
              operation_id: "op2",
              repository_id: "repo-f",
              status: "completed",
              mode: "manual",
              created_at: "2025-03-11T09:00:00Z",
              started_at: "2025-03-11T09:00:00Z",
              finished_at: "2025-03-11T09:01:00Z",
              seen: 12,
              new_entries: 1,
              changed: 0,
              errors: 0,
            },
            {
              operation_id: "op1",
              repository_id: "repo-f",
              status: "failed",
              mode: "periodic",
              created_at: "2025-03-10T09:00:00Z",
              started_at: "2025-03-10T09:00:00Z",
              seen: 3,
              new_entries: 0,
              changed: 0,
              errors: 2,
            },
          ],
        },
      },
      [`GET ${base}/api/v1/storage/repositories/repo-f/verifications/op1`]: {
        body: {
          operation_id: "op1",
          repository_id: "repo-f",
          status: "failed",
          mode: "periodic",
          created_at: "2025-03-10T09:00:00Z",
          started_at: "2025-03-10T09:00:00Z",
          seen: 3,
          new_entries: 0,
          changed: 0,
          errors: 2,
        },
      },
      [`GET ${base}/api/v1/storage/audit*`]: () => ({
        body: {
          events: [
            { event_id: "e2", action: "detach_repository", target_id: "repo-f", result: "rejected", occurred_at: "2025-03-11T10:00:00Z" },
            { event_id: "e1", action: "create_repository", target_id: "repo-f", actor_name: "Mina", result: "succeeded", occurred_at: "2025-03-10T10:00:00Z" },
            // No longer registered: the event says what it was called.
            { event_id: "e0", action: "remove_repository", target_id: "repo-gone", target_name: "Old phone", result: "succeeded", occurred_at: "2025-03-09T10:00:00Z" },
          ],
        },
      }),
      [`GET ${base}/api/v1/storage/diagnostics`]: {
        body: {
          items: [{ target_type: "repository", target_id: "repo-f", marker_uuid: "marker-123", case_behavior_known: true, case_sensitive: true }],
        },
      },
      [`GET ${base}/api/v1/storage/repositories/repo-f/recovery`]: () => ({
        body: {
          repository_id: "repo-f",
          trash: { held_count: 0 },
          receipts: [],
          items: posts.some((post) => post.startsWith("delete-item"))
            ? []
            : [{ id: "i1", path: "staging/upload-1.part", class: "staging", disposition: "preserved", size: 2048, detail: "An unfinished upload", actions: ["export", "delete"] }],
        },
      }),
      [`DELETE ${base}/api/v1/storage/repositories/repo-f/recovery/items/*`]: (request: { url: string }) => {
        posts.push(`delete-item ${request.url.split("/items/")[1]}`);
        return { body: {} };
      },
      [`POST ${base}/api/v1/storage/locations/*/detach`]: (request: { url: string }) => {
        posts.push(`detach ${request.url.split("/locations/")[1]}`);
        return { body: {} };
      },
      [`POST ${base}/api/v1/assets/remove-missing`]: (request: { body?: string | null }) => {
        posts.push(`remove-missing ${request.body}`);
        return { body: {} };
      },
      [`POST ${base}/api/v1/assets/empty-trash`]: (request: { body?: string | null }) => {
        posts.push(`empty-trash ${request.body}`);
        return { body: {} };
      },
      [`POST ${base}/api/v1/repositories/*/stacks/detect`]: (request: { url: string }) => {
        posts.push(`stacks ${request.url.split("/repositories/")[1]}`);
        return { body: { stacks_created: 3 } };
      },
      [`POST ${base}/api/v1/events/rebuild`]: () => {
        posts.push("events");
        return { body: {} };
      },
      [`POST ${base}/api/v1/people/rebuild*`]: () => {
        posts.push("people");
        return { body: {} };
      },
      [`POST ${base}/api/v1/locations/rebuild`]: (request: { body?: string | null }) => {
        posts.push(`rebuild ${request.body}`);
        return { body: {} };
      },
    },
  };
  let app;
  try {
    app = await open("./App.tsx", { ...options, host: { handlers: { "locks.acquire": "1", "locks.release": null } } });
  } catch (error) {
    if ((error as { code?: string }).code !== "ERR_NSH_TEST_UNSUPPORTED") throw error;
    app = await open("./App.tsx", options);
  }
  await app.press("label:Settings");
  await app.press("label:Storage");
  await app.waitFor("id:repository-row-repo-f");

  // web/'s Activity: the audit trail as sentences, named from the view.
  await app.waitFor("text:Created the Repository Family.");
  await app.waitFor("text:Refused");
  await app.waitFor("text:By Mina");
  await app.waitFor("text:Removed the Repository Old phone from Lumilio.");
  // The row's last scan and the Locations' folders come with the view.
  await app.waitFor("id:repository-row-repo-f >> text:2 hours ago");
  await app.waitUntil(() => app.texts().includes("/data/storage"));
  // web/'s status sentence and Attention group name the missing files.
  await app.waitUntil(() => app.texts().includes("2 assets are missing. All storage is reachable, with 9 GB free."));
  await app.waitFor("text:Family has 2 missing assets.");
  // Missing files make Review missing the row's action; it opens the view.
  await app.press("id:repository-row-repo-f >> label:Review missing");
  await app.waitFor("label:Photo: GONE_1.jpg");
  expect(lists).toContain(JSON.stringify({ lifecycle_state: "missing", repository_id: "repo-f" }));
  await app.waitFor("text:Metadata is kept. Missing assets return automatically when their files are found by a scan.");
  await app.press("label:Remove missing items");
  await app.press("role:alertdialog >> label:Remove 2 assets");
  await app.waitUntil(() => posts.some((post) => post.startsWith("remove-missing")));
  expect(JSON.parse(posts.find((post) => post.startsWith("remove-missing"))!.slice("remove-missing ".length))).toEqual({ repository_id: "repo-f", confirm: true });

  await app.press("label:Settings");
  await app.press("label:Storage");
  // Scan history: the newest run first and selected; another shows its facts.
  await app.press("label:Actions for Family");
  await app.press("label:Scan history");
  await app.waitFor("text:Started by you");
  await app.press("text:Failed");
  await app.waitFor("text:Scheduled");
  await app.waitFor("text:op1");
  await app.press("role:dialog >> label:Close >> nth=0");

  // Details: the inspector's facts, quiet zeros left out, the diagnostics' identity.
  await app.press("label:Actions for Family");
  await app.press("label:Details");
  await app.waitFor("text:Where this Repository is measured and what the Server allows for it.");
  await app.waitFor("text:marker-123");
  await app.waitFor("text:Case-sensitive");
  expect(app.count("text:Held in Trash")).toBe(0);
  await app.press("role:dialog >> label:Close >> nth=0");

  await app.press("label:Actions for Family");
  await app.press("label:Detect stacks");
  await app.waitFor("text:Detected 3 stacks for Family.");
  await app.press("label:Actions for Family");
  await app.press("label:Rebuild location");
  await app.waitFor("text:Location rebuild queued for Family.");
  await app.press("label:Actions for Family");
  await app.press("label:Empty trash");
  await app.press("role:alertdialog >> label:Empty trash of Family");
  await app.waitUntil(() => posts.some((post) => post.startsWith("empty-trash")));
  // The Recovery inventory's preserved items: Delete from disk, confirmed.
  await app.press("label:Actions for Family");
  await app.press("label:Recovery inventory");
  await app.waitFor("text:upload-1.part");
  await app.waitFor("text:2 KB");
  await app.press("label:Actions for upload-1.part");
  await app.press("label:Delete upload-1.part");
  await app.press("role:alertdialog >> label:Delete upload-1.part");
  await app.waitUntil(() => posts.includes("delete-item i1"));
  await app.waitFor("text:upload-1.part was deleted.");
  await app.press("role:dialog >> label:Close >> nth=0");

  // An empty external Storage Location: its folder and capacity, and Remove,
  // which removes the registration only.
  await app.waitUntil(() => app.texts().includes("/mnt/backup"));
  await app.waitFor("text:3 GB");
  await app.waitFor("text:Registered Storage Location with no Repositories. Detaching removes the registration only; nothing on disk is deleted.");
  await app.press("label:Actions for Backup");
  await app.press("label:Remove Storage Location");
  await app.press("role:alertdialog >> label:Remove Backup");
  await app.waitUntil(() => posts.includes("detach loc-ext/detach"));
  await app.waitFor("text:Storage Location removed from Lumilio.");

  // The page's More menu: web/'s Maintenance commands.
  await app.press("label:More storage actions");
  await app.press("label:Rebuild events");
  await app.waitUntil(() => posts.includes("events"));
  await app.press("label:More storage actions");
  await app.press("label:Rebuild people");
  await app.waitUntil(() => posts.includes("people"));
  expect(posts).toContain("stacks repo-f/stacks/detect");
  expect(posts.find((post) => post.startsWith("rebuild"))).toBe(`rebuild ${JSON.stringify({ repository_id: "repo-f" })}`);
  expect(JSON.parse(posts.find((post) => post.startsWith("empty-trash"))!.slice("empty-trash ".length))).toEqual({ repository_id: "repo-f", confirm: true });
});
