// Downloading in a desktop app: where the user says a file goes, what
// ext/lumilio-files is asked to save there, and what the app says of it.
// Streaming to the disk is crates/file-download's own tests'.
import { expect, open, test, type App } from "nsh/test";
import { identity, nativeAuth } from "./nativeAuth";

const base = "http://localhost:6680";
const id = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, "0")}`;

interface Saved {
  url: string;
  headers: Record<string, string>;
  body: unknown;
  path: string;
}
/** A Server's answer the test holds back: `save` starts it, `started` tells that it did. */
function held() {
  let settle!: { resolve: (refused: null) => void; reject: (error: Error) => void };
  let begin!: () => void;
  const started = new Promise<void>((resolve) => (begin = resolve));
  const save = () =>
    new Promise<null>((resolve, reject) => {
      settle = { resolve, reject };
      begin();
    });
  return { save, started, finish: () => settle.resolve(null), fail: () => settle.reject(new Error("aborted")) };
}

type Save = (saved: Saved) => number | null | Promise<number | null>;

function photo(n: number) {
  const taken = "2025-03-10T10:00:00Z";
  const asset = { asset_id: id(n), content_id: id(n), type: "PHOTO", original_filename: `IMG_${n}.jpg`, mime_type: "image/jpeg", upload_time: taken, taken_time: taken, lifecycle_state: "active" };
  return {
    id: `media:${id(n)}`,
    type: "media_item",
    media_item: {
      media_item_id: id(n),
      media_kind: "photo",
      composition: { component_count: 1, has_raw: false, has_jpeg: true, has_live_video: false },
      primary_asset: { ...asset, status: { state: "completed" }, owner_id: 1, width: 3000, height: 2000, duration: null },
    },
  };
}

/** The desktop app, signed in to this computer's Server; null with --target web, which has no desktop app. */
async function openDesktop({ photos = 0, path = "/home/me/chosen" as string | null, save = (() => null) as Save, modules = {}, network = {} } = {}) {
  const saves: Saved[] = [];
  const asked: unknown[] = [];
  const shown: string[] = [];
  let tokens = 0;
  const auth = nativeAuth({
    [`GET ${base}/api/v1/auth/browser-capabilities`]: { body: { insecure_transport: false, passkey_available: false } },
    [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
    [`POST ${base}/api/v1/auth/refresh`]: () => ({ body: { token: `t${++tokens}`, csrfToken: "c" } }),
    [`GET ${base}/api/v1/auth/me`]: { body: { user_id: 1, username: "admin", display_name: "", role: "admin", permissions: [], is_active: true, created_at: "", updated_at: "" } },
    [`GET ${base}/api/v1/auth/media-token`]: { body: { token: "mt1", expires_at: "2099-01-01T00:00:00Z" } },
    [`GET ${base}/api/v1/auth/mfa`]: { body: { totp_enabled: false, passkey_count: 0, recovery_codes_remaining: 0 } },
    [`POST ${base}/api/v1/auth/security/verify`]: { body: { security_token: "s", expires_at: "" } },
    [`POST ${base}/api/v1/auth/mfa/totp/setup`]: { body: { secret: "ABC", otpauth_uri: "otpauth://totp/x?secret=ABC", setup_token: "st", account_name: "a", issuer: "i", expires_at: "" } },
    [`POST ${base}/api/v1/auth/mfa/totp/enable`]: { body: { status: { totp_enabled: true }, session: { token: "t2", csrfToken: "c2" }, recovery_codes: ["aaaaa-bbbbb", "ccccc-ddddd"] } },
  });
  let app: App;
  try {
    app = await open("./App.tsx", {
      platform: "macos",
      width: 1400,
      height: 1000,
      modules: {
        "lumilio-desktop": { "LocalServer.start": async () => 6680, "LocalServer.stop": async () => true },
        "lumilio-auth": auth.module,
        "lumilio-files": {
          "Downloads.chooseFile": async (name: string) => (asked.push(name), path),
          "Downloads.chooseFolder": async () => (asked.push("folder"), path),
          "Downloads.save": async (_download: unknown, url: string, headers: Record<string, string>, body: string | null, to: string, name: string | null) => {
            const saved = { url, headers, body: body === null ? null : JSON.parse(body), path: name === null ? to : `${to}/${name}` };
            saves.push(saved);
            const refused = await save(saved);
            return refused === null ? { path: saved.path } : { refused };
          },
          "Downloads.show": async (file: string) => void shown.push(file),
          ...modules,
        },
      },
      network: {
        ...identity(base),
        [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
        [`GET ${base}/api/v1/health`]: { body: { status: "ok" } },
        [`POST ${base}/api/v1/assets/list`]: { body: { items: Array.from({ length: photos }, (_, n) => photo(n + 1)), limit: 50, offset: 0, total_visible: photos } },
        [`GET ${base}/api/v1/settings/system`]: { body: { backup: { enabled: true, interval_hours: 24, keep_last: 14 } } },
        [`GET ${base}/api/v1/settings/backups`]: {
          body: { backups: [{ name: "library.sqlite3", restore_point: false, created_at: "2025-03-10T10:00:00Z", size_bytes: 2048, app_version: "1.0.0", sqlite_version: "3" }] },
        },
        [`GET ${base}/api/v1/settings/backup-restores/latest`]: { status: 404, body: {} },
        ...network,
      },
    });
  } catch (error) {
    if ((error as { code?: string }).code === "ERR_NSH_TEST_UNSUPPORTED") return null;
    throw error;
  }
  return { app, saves, asked, shown };
}

/** Selects the photos and presses Download All. A press ends once the app is at rest, which a download under way keeps it from. */
async function downloadSelected(app: App, photos: number, started?: Promise<void>) {
  await app.waitFor("label:Photo: IMG_1.jpg");
  await app.press("label:Select");
  for (let n = 1; n <= photos; n++) await app.press(`label:Photo: IMG_${n}.jpg`);
  await app.waitFor(`text:${photos} selected`);
  await app.press("label:Actions");
  const pressed = app.press("label:Download All");
  await (started ?? pressed);
  // Until it has closed, the menu takes what is pressed next.
  await app.waitUntil(() => app.count("role:menuitem") === 0);
}

async function downloadBackup(app: App) {
  await app.press("label:Settings");
  await app.press("label:Server");
  await app.waitFor("text:library.sqlite3");
  await app.press("label:More actions >> nth=0");
  await app.press("label:Download");
}

test("many photos are one archive at the place the user chose; the app says it is under way, then shows it", async () => {
  const { save, started, finish } = held();
  const opened = await openDesktop({ photos: 11, path: "/home/me/trip.zip", save });
  if (!opened) return;
  const { app, saves, asked, shown } = opened;
  await downloadSelected(app, 11, started);
  await app.waitFor("text:Downloading trip.zip");
  // It stays for as long as the download takes.
  await app.wait(6000);
  await app.waitFor("text:Downloading trip.zip");
  finish();
  await app.waitFor("text:trip.zip is saved.");
  await app.waitFor("text:Downloading trip.zip", { state: "gone" });
  expect(asked).toEqual(["lumilio-assets.zip"]);
  expect(saves).toHaveLength(1);
  expect(saves[0]).toMatchObject({ url: `${base}/api/v1/assets/download`, path: "/home/me/trip.zip" });
  expect((saves[0].body as { asset_ids: string[] }).asset_ids.toSorted()).toEqual(Array.from({ length: 11 }, (_, n) => id(n + 1)));
  expect(saves[0].headers).toMatchObject({ Authorization: "Bearer t1", "Content-Type": "application/json" });
  await app.wait(400);
  await app.press("label:Show in folder");
  expect(shown).toEqual(["/home/me/trip.zip"]);
});

test("a few photos go to one folder, each whether or not another failed", async () => {
  const opened = await openDesktop({ photos: 3, path: "/home/me/trip", save: ({ url }) => (url.includes(id(2)) ? 404 : null) });
  if (!opened) return;
  const { app, saves, asked } = opened;
  await downloadSelected(app, 3);
  await app.waitFor("text:2 files are saved.");
  await app.waitFor("text:1 file could not be saved.");
  expect(asked).toEqual(["folder"]);
  expect(saves.map(({ url, path, body }) => ({ url, path, body })).toSorted((a, b) => a.path.localeCompare(b.path))).toEqual(
    [1, 2, 3].map((n) => ({ url: `${base}/api/v1/assets/${id(n)}/original?mt=mt1`, path: `/home/me/trip/IMG_${n}.jpg`, body: null })),
  );
});

test("the export dialog stays while no place is chosen, and goes once one is, so Cancel is in reach", async () => {
  const { save, started, fail } = held();
  let place: string | null = null;
  const opened = await openDesktop({ photos: 1, save, modules: { "Downloads.chooseFile": async () => place } });
  if (!opened) return;
  const { app } = opened;
  await app.press("label:Photo: IMG_1.jpg");
  await app.waitFor("id:viewer");
  await app.press("label:Download");
  await app.press("label:Export photo");
  await app.press("role:dialog >> label:Export");
  await app.waitFor("text:Exports this photo without Studio edits.");
  place = "/home/me/small.jpg";
  void app.press("role:dialog >> label:Export");
  await started;
  await app.waitFor("text:Downloading small.jpg");
  await app.waitFor("text:Exports this photo without Studio edits.", { state: "gone" });
  await app.wait(400);
  // The viewer is still open, under the toast.
  await app.press("label:Cancel");
  fail();
  await app.waitFor("text:Downloading small.jpg", { state: "gone" });
});

test("Cancel ends a download and says nothing more; no place chosen starts none", async () => {
  const { save, started, fail } = held();
  const opened = await openDesktop({ photos: 2, save });
  if (!opened) return;
  const { app, saves } = opened;
  await downloadSelected(app, 2, started);
  await app.waitFor("text:Downloading 2 files");
  await app.wait(400);
  await app.press("label:Cancel");
  // As ext/lumilio-files does once the download is aborted.
  fail();
  await app.waitFor("text:Downloading 2 files", { state: "gone" });
  await app.wait(400);
  expect(saves).toHaveLength(1);
  expect(app.texts().filter((text) => /saved|failed/i.test(text))).toEqual([]);

  const declined = await openDesktop({ photos: 2, path: null });
  await downloadSelected(declined!.app, 2);
  await declined!.app.waitUntil(() => declined!.asked.length === 1);
  await declined!.app.wait(400);
  expect(declined!.saves).toEqual([]);
  expect(declined!.app.texts().filter((text) => /Download(ing| started)/.test(text))).toEqual([]);
});

test("a sign-in that ran out is renewed once; what cannot be saved says why", async () => {
  const opened = await openDesktop({ save: ({ headers }) => (headers.Authorization === "Bearer t1" ? 401 : null) });
  if (!opened) return;
  await downloadBackup(opened.app);
  await opened.app.waitFor("text:chosen is saved.");
  expect(opened.asked).toEqual(["library.sqlite3"]);
  expect(opened.saves.map(({ url, headers, path }) => [url, headers.Authorization, path])).toEqual(
    ["Bearer t1", "Bearer t2"].map((token) => [`${base}/api/v1/settings/backups/library.sqlite3/download`, token, "/home/me/chosen"]),
  );

  const full = await openDesktop({ save: ({ path }) => Promise.reject(new Error(`${path}: No space left on device`)) });
  await downloadBackup(full!.app);
  await full!.app.waitFor("text:chosen could not be saved.");
  await full!.app.waitFor("text:/No space left on device/");
  expect(full!.saves).toHaveLength(1);
  await full!.app.waitFor("text:/^Downloading /", { state: "gone" });
});

test("signing out ends the downloads before the sign-in goes", async () => {
  const { save, started, fail } = held();
  const opened = await openDesktop({ photos: 2, save });
  if (!opened) return;
  const { app, saves } = opened;
  await downloadSelected(app, 2, started);
  await app.waitFor("text:Downloading 2 files");
  // Awaited, so the wait for the menu starts once the presses before it are over.
  await app.press("label:admin");
  await app.waitFor("label:Sign out");
  void app.press("label:Sign out");
  await app.wait(400);
  // As ext/lumilio-files does once the download is aborted.
  fail();
  await app.waitFor("text:Enter your username to continue.");
  await app.wait(400);
  expect(saves).toHaveLength(1);
  expect(app.texts().filter((text) => /saved|expired/i.test(text))).toEqual([]);
});

test("a browser's download renews a sign-in that ran out, too", async () => {
  const sent: string[] = [];
  let tokens = 0;
  let app: App;
  try {
    app = await open("./App.tsx", {
      platform: "web",
      width: 1400,
      height: 1000,
      host: {
        handlers: {
          "locks.acquire": "1",
          "locks.release": null,
          "download.fetch": ({ headers }: { headers: Record<string, string> }) => {
            sent.push(headers.Authorization);
            if (sent.length === 1) throw new Error("download failed: 401");
            return "lumilio-assets.zip";
          },
        } as never,
      },
      network: {
        "GET */api/v1/setup/status": { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
        "GET */api/v1/auth/csrf": { body: { csrfToken: "p" } },
        "POST */api/v1/auth/refresh": () => ({ body: { token: `t${++tokens}`, csrfToken: "c" } }),
        "GET */api/v1/auth/me": { body: { user_id: 1, username: "admin", display_name: "", role: "admin", permissions: [], is_active: true, created_at: "", updated_at: "" } },
        "GET */api/v1/auth/media-token": { body: { token: "mt1", expires_at: "2099-01-01T00:00:00Z" } },
        "POST */api/v1/assets/list": { body: { items: Array.from({ length: 11 }, (_, n) => photo(n + 1)), limit: 50, offset: 0, total_visible: 11 } },
      },
    });
  } catch (error) {
    if ((error as { code?: string }).code === "ERR_NSH_TEST_UNSUPPORTED") return;
    throw error;
  }
  await downloadSelected(app, 11);
  await app.waitFor("text:Download started");
  expect(sent).toEqual(["Bearer t1", "Bearer t2"]);
});

test("recovery codes are written where the user says, or the app says they are not", async () => {
  const written: string[][] = [];
  const opened = await openDesktop({
    path: "/home/me/codes.txt",
    modules: {
      "Downloads.write": async (path: string, content: string) => {
        written.push([path, content]);
        if (written.length === 1) throw new Error("/home/me/codes.txt: No space left on device");
      },
    },
  });
  if (!opened) return;
  const { app, asked } = opened;
  await app.press("label:Settings");
  await app.waitFor("text:Not configured yet. Secure your account with TOTP.");
  await app.press("label:Manage >> nth=0");
  await app.press("role:dialog >> label:Enable TOTP");
  await app.waitFor("text:Confirm account security");
  await app.type("label:Current password", "secret");
  await app.press("label:Continue");
  await app.type("label:Enter the 6-digit code", "123456");
  await app.press("label:Enable TOTP");
  await app.waitFor("text:aaaaa-bbbbb");
  await app.press("label:Download");
  await app.waitFor("text:The codes were not saved. Try again, or copy them.");
  await app.press("label:Download");
  await app.waitFor("text:The codes were not saved. Try again, or copy them.", { state: "gone" });
  await app.waitUntil(() => written.length === 2);
  expect(asked).toEqual(["lumilio-recovery-codes.txt", "lumilio-recovery-codes.txt"]);
  expect(written[1][0]).toBe("/home/me/codes.txt");
  expect(written[1][1]).toContain("aaaaa-bbbbb\nccccc-ddddd");
});
