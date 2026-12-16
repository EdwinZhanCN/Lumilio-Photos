// Settings → Server's backups against stubbed facts: Back up now, the table,
// Download through the host, and Restore only after confirming.
import { expect, open, test } from "nsh/test";

const base = "*";
const me = { body: { user_id: 1, username: "admin", display_name: "", role: "admin", permissions: [], is_active: true, created_at: "", updated_at: "" } };
const entry = (name: string, restore_point = false) => ({
  name,
  restore_point,
  created_at: "2025-03-10T10:00:00Z",
  size_bytes: 2048,
  app_version: "1.0.0",
  sqlite_version: "3",
});

test("backups: Back up now, Download names the file, Restore asks first and follows the operation", async () => {
  const calls: string[] = [];
  let list = [entry("20250310T100000Z-library.sqlite3")];
  const downloads: unknown[] = [];
  const handlers = {
    "locks.acquire": "1",
    "locks.release": null,
    "download.fetch": (data: unknown) => {
      downloads.push(data);
      return "ok";
    },
    "page.reload": null,
  };
  let app;
  try {
    app = await open("./App.tsx", {
      platform: "web",
      width: 1400,
      height: 1000,
      host: { handlers },
      network: {
        [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
        [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
        [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
        [`GET ${base}/api/v1/auth/me`]: me,
        [`POST ${base}/api/v1/assets/list`]: { body: { items: [], limit: 50, offset: 0, total_visible: 0 } },
        [`GET ${base}/api/v1/settings/system`]: { body: { backup: { enabled: true, interval_hours: 24, keep_last: 14 } } },
        [`GET ${base}/api/v1/settings/backups`]: () => ({ body: { backups: list } }),
        [`POST ${base}/api/v1/settings/backups`]: () => {
          calls.push("create");
          list = [entry("20250311T100000Z-library.sqlite3"), ...list];
          return { status: 202, body: {} };
        },
        [`GET ${base}/api/v1/settings/backup-restores/latest`]: { status: 404, body: {} },
        [`POST ${base}/api/v1/settings/backups/*/restore`]: (request: { url: string }) => {
          calls.push(`restore ${decodeURIComponent(request.url.split("/backups/")[1].split("/")[0])}`);
          return { status: 202, body: { id: "op1", backup_name: "x", status: "staged", requested_at: "", updated_at: "" } };
        },
        [`GET ${base}/api/v1/settings/backup-restores/op1`]: { body: { id: "op1", backup_name: "x", status: "installing", requested_at: "", updated_at: "" } },
      },
    });
  } catch (error) {
    if ((error as { code?: string }).code === "ERR_NSH_TEST_UNSUPPORTED") return;
    throw error;
  }
  await app.press("label:Settings");
  await app.press("label:Server");
  await app.waitFor("text:Database backups");
  await app.waitFor("text:20250310T100000Z-library.sqlite3");
  await app.press("label:Back up now");
  await app.waitFor("text:Backup queued. It appears below when finished.");
  await app.waitFor("text:20250311T100000Z-library.sqlite3");
  expect(calls).toEqual(["create"]);

  await app.press("label:More actions >> nth=0");
  await app.press("label:Download");
  await app.waitUntil(() => downloads.length === 1);
  expect(downloads[0]).toMatchObject({ method: "GET", filename: "20250311T100000Z-library.sqlite3", useFilename: true } as never);

  await app.press("label:Restore >> nth=0");
  await app.waitFor("text:Replace the current database?");
  expect(calls).toEqual(["create"]);
  await app.press("role:alertdialog >> label:Restore");
  await app.waitUntil(() => calls.length === 2);
  expect(calls[1]).toBe("restore 20250311T100000Z-library.sqlite3");
  await app.waitFor("text:/^Restoring/");
});
