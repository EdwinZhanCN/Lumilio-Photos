// The desktop app around the app, with a stand-in for the native crate that
// runs the Server. The tray and quitting are the system's: checked by hand.
import { expect, open, test } from "nsh/test";
import { identity, nativeAuth, type Routes } from "./nativeAuth";

const LOCAL = "http://localhost:6680";
const REMOTE = "http://10.0.0.9:6680";
const SIGN_IN = "text:Enter your username to continue.";

const setup = (admin: boolean) => ({ body: { admin_initialized: admin, primary_repository_initialized: admin, runtime_state: "ready" } });
const routes = (origin: string): Routes => ({
  ...identity(origin),
  [`GET ${origin}/api/v1/auth/browser-capabilities`]: { body: { insecure_transport: false, passkey_available: false } },
  [`GET ${origin}/api/v1/setup/status`]: setup(true),
  [`GET ${origin}/api/v1/auth/csrf`]: { status: 401, body: {} },
});
const signedIn = (origin: string): Routes => ({
  ...routes(origin),
  [`GET ${origin}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
  [`POST ${origin}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
  [`POST ${origin}/api/v1/auth/logout`]: { body: {} },
  [`GET ${origin}/api/v1/auth/me`]: { body: { user_id: 1, username: "admin", display_name: "", role: "admin", permissions: [], is_active: true, created_at: "", updated_at: "" } },
  [`GET ${origin}/api/v1/auth/media-token`]: { body: { token: "mt1", expires_at: "2099-01-01T00:00:00Z" } },
  [`GET ${origin}/api/v1/health`]: { body: { status: "ok" } },
  [`POST ${origin}/api/v1/assets/list`]: { body: { items: [], limit: 50, offset: 0, total_visible: 0 } },
});

// Null in a browser (--target web): it runs no desktop app, so there is nothing
// to check there. The headless run checks every test here.
async function openDesktop(start: () => Promise<number>, served: Routes, options: { server?: string; calls?: string[]; auth?: object; nearby?: object; ended?: () => Promise<string | null> } = {}) {
  const auth = nativeAuth(served, options.calls);
  try {
    return await open("./App.tsx", {
      platform: "macos",
      width: 1280,
      height: 800,
      network: auth.network,
      storage: options.server ? { "pref:server": JSON.stringify(options.server) } : {},
      modules: {
        "lumilio-desktop": {
          "LocalServer.start": start,
          "LocalServer.stop": async () => Boolean(options.calls?.push("stop this computer's Server") ?? true),
          "LocalServer.ended": options.ended ?? (async () => null),
          "Folders.waiting": async () => null,
        },
        "lumilio-auth": { ...auth.module, ...options.auth },
        "lumilio-mdns": { "Nearby.start": async () => null, ...options.nearby },
      },
    });
  } catch (error) {
    if ((error as { code?: string }).code === "ERR_NSH_TEST_UNSUPPORTED") return null;
    throw error;
  }
}

test("the app opens on this computer's Server and names its address", async () => {
  const app = await openDesktop(async () => 6681, routes("http://localhost:6681"));
  if (!app) return;
  await app.waitFor("text:Enter your username to continue.");
  expect(app.texts()).toContain("This computer");
  expect(app.texts()).toContain("http://localhost:6681");
});

test("registration on the Server in use follows its switch", async () => {
  const origin = "http://localhost:6680";
  const registered: string[] = [];
  const network = (open: boolean) => ({
    ...routes(origin),
    [`GET ${origin}/api/v1/setup/status`]: { body: { ...setup(true).body, registration_open: open } },
    [`POST ${origin}/api/v1/auth/register/start`]: (request: { body?: string | null }) => {
      registered.push(request.body ?? "");
      return { status: 409, headers: { "content-type": "application/problem+json" }, body: { type: "about:blank", status: 409, instance: "urn:lumilio:problem:x" } };
    },
  });
  const closed = await openDesktop(async () => 6680, network(false));
  if (!closed) return;
  await closed.waitFor("text:Enter your username to continue.");
  expect(closed.count("label:Create an account")).toBe(0);

  const app = await openDesktop(async () => 6680, network(true));
  if (!app) return;
  await app.press("label:Create an account");
  await app.type("label:Admin username", "ana");
  await app.type("label:Password", "correct horse 1");
  await app.type("label:Confirm password", "correct horse 1");
  expect(app.texts()).toContain(origin);
  await app.press("label:Continue");
  await app.waitUntil(() => registered.length === 1);
  expect(registered).toEqual(['{"username":"ana","password":"correct horse 1"}']);
});

test("closing the window hides it", async () => {
  const app = await openDesktop(async () => 6680, routes("http://localhost:6680"));
  if (!app) return;
  await app.waitFor("text:Enter your username to continue.");
  // Named this way because the source gate reads a bare `window` as the browser's.
  const main = app["window"]("main");
  await main.pressClose();
  expect(main.state()).toMatchObject({ visible: false });
  expect(app.windowIds()).toContain("main");
});

test("a Server that does not start says why and can be tried again", async () => {
  let tries = 0;
  const app = await openDesktop(async () => {
    if (++tries === 1) throw new Error("no free port from 6680 to 6700");
    return 6680;
  }, routes("http://localhost:6680"));
  if (!app) return;
  await app.waitFor("text:The Server on this computer did not start");
  expect(app.texts().join(" ")).toContain("no free port from 6680 to 6700");
  await app.press("label:Retry");
  await app.waitFor("text:Enter your username to continue.");
});

test("another Server is checked before it is used", async () => {
  const found: { status?: number; body: object | string }[] = [
    { status: 404, body: {} },
    { body: "<html>" },
    { status: 502, body: "" },
    identity(REMOTE, "9.0", "9.0")[`GET ${REMOTE}/api/server`] as { body: object },
    identity(REMOTE, "0.9", "0.1")[`GET ${REMOTE}/api/server`] as { body: object },
  ];
  const app = await openDesktop(async () => 6680, { ...routes(LOCAL), [`GET ${REMOTE}/api/server`]: () => found.shift()! });
  if (!app) return;
  await app.waitFor(SIGN_IN);
  await app.press("label:Change Server");
  await app.type("label:Server address", "10.0.0.9:6680");
  for (const refusal of [
    `${REMOTE} is not a Lumilio Server.`,
    `${REMOTE} is not a Lumilio Server.`,
    `No Lumilio Server answered at ${REMOTE}.`,
    "The Server is newer and no longer works with this version of the app.",
    "The Server is too old for this version of the app.",
  ]) {
    await app.press("label:Connect");
    await app.waitFor(`text:${refusal}`);
  }
  expect(found).toHaveLength(0);
  await app.press("label:Back");
  await app.waitFor(SIGN_IN);
});

test("Servers in the local network are offered by name once they have answered", async () => {
  const NAS = "http://192.168.1.5:6680";
  const OLD = "http://192.168.1.6:6680";
  const calls: string[] = [];
  let search = 0;
  let found = { version: 1, servers: [{ name: "nas", address: "192.168.1.5:6680" }] };
  const nearby = {
    "Nearby.start": async () => ++search,
    "Nearby.servers": async (asked: number) => (calls.includes(`end search ${asked}`) ? null : found),
    "Nearby.stop": async (ended: number) => void calls.push(`end search ${ended}`),
  };
  const served = { ...routes(LOCAL), ...identity(NAS), ...identity(OLD, "0.9", "0.1"), "GET http://192.168.1.7:80/api/server": { status: 404, body: "" } };
  const app = await openDesktop(async () => 6680, served, { calls, nearby });
  if (!app) return;
  await app.waitFor(SIGN_IN);
  await app.press("label:Change Server");
  await app.waitFor(`label:nas (${NAS})`);
  // Another comes, and something that is no Server.
  found = {
    version: 2,
    servers: [
      { name: "attic", address: "192.168.1.6:6680" },
      { name: "nas", address: "192.168.1.5:6680" },
      { name: "printer", address: "192.168.1.7:80" },
    ],
  };
  await app.waitFor(`label:attic (${OLD})`);
  expect(app.count("role:group >> role:button")).toBe(2);
  await app.press(`label:attic (${OLD})`);
  await app.waitFor("text:The Server is too old for this version of the app.");
  await app.press("label:Back");
  await app.waitUntil(() => calls.includes("end search 1"));
  await app.press("label:Change Server");
  await app.waitFor(`label:nas (${NAS})`);
  await app.press(`label:nas (${NAS})`);
  // The choice takes effect at the next start.
  await app.waitUntil(() => calls.includes("stop this computer's Server"));
});

test("a kept sign-in opens the library, and signing out drops it", async () => {
  const calls: string[] = [];
  const app = await openDesktop(async () => 6681, signedIn("http://localhost:6681"), { calls });
  if (!app) return;
  await app.waitFor("text:No assets yet");
  // By a name of its own: this computer's Server can get another port.
  expect(calls.slice(0, 3)).toEqual(["open http://localhost:6681 as This computer", "GET /api/v1/auth/csrf", "POST /api/v1/auth/refresh"]);
  await app.press("label:admin");
  await app.press("label:Sign out");
  await app.waitFor(SIGN_IN);
  expect(calls.indexOf("forget") > calls.indexOf("POST /api/v1/auth/logout")).toBe(true);
});

test("signing out says so when the system keeps the sign-in", async () => {
  const forget = async () => {
    throw new Error("User canceled the operation.");
  };
  const app = await openDesktop(async () => 6681, signedIn("http://localhost:6681"), { auth: { "Auth.forget": forget } });
  if (!app) return;
  await app.waitFor("text:No assets yet");
  await app.press("label:admin");
  await app.press("label:Sign out");
  await app.waitFor(SIGN_IN);
  expect(app.texts()).toContain("Signed out, but your system kept the sign-in on this computer. Sign in and out to remove it.");
});

test("a chosen Server that is away can be tried again, before anything is signed in", async () => {
  let away = true;
  const calls: string[] = [];
  const served = signedIn(REMOTE);
  const app = await openDesktop(
    async () => {
      throw new Error("this computer's Server is not the one chosen");
    },
    { ...served, [`GET ${REMOTE}/api/server`]: () => (away ? { status: 502, body: "" } : (identity(REMOTE)[`GET ${REMOTE}/api/server`] as object)) },
    { server: REMOTE, calls },
  );
  if (!app) return;
  await app.waitFor("text:The Server does not answer");
  expect(app.texts()).toContain(REMOTE);
  expect(calls).toEqual([]);
  await app.press("label:Use another Server");
  expect(app.count("label:Use the Server on this computer")).toBe(1);
  await app.press("label:Back");
  away = false;
  await app.press("label:Retry");
  await app.waitFor("text:No assets yet");
  expect(calls[0]).toBe(`open ${REMOTE} as ${REMOTE}`);
});

test("an older Server that still works is mentioned once in the app", async () => {
  const app = await openDesktop(async () => 6680, { ...signedIn(REMOTE), ...identity(REMOTE, "1.0") }, { server: REMOTE });
  if (!app) return;
  await app.waitFor("text:The Server is older than this app");
  await app.waitFor("text:No assets yet");
});

test("a Server replaced by one that does not fit covers the app until it is settled", async () => {
  let served = identity(LOCAL);
  let expired = false;
  const calls: string[] = [];
  const app = await openDesktop(
    async () => 6680,
    {
      ...signedIn(LOCAL),
      [`GET ${LOCAL}/api/server`]: () => served[`GET ${LOCAL}/api/server`] as object,
      [`GET ${LOCAL}/api/v1/albums*`]: () => (expired ? { status: 401, body: {} } : { body: { albums: [], total: 0 } }),
    },
    { calls },
  );
  if (!app) return;
  await app.waitFor("text:No assets yet");
  served = identity(LOCAL, "9.0", "9.0");
  expired = true;
  calls.length = 0;
  await app.press("label:Albums");
  await app.waitFor("text:Update this app");
  expect(calls).toEqual([]);
  served = identity(LOCAL);
  expired = false;
  await app.press("label:Retry");
  await app.waitUntil(() => app.count("text:Update this app") === 0);
  // Still signed in, where it was.
  expect(app.texts()).toContain("Albums");
  expect(app.count(SIGN_IN)).toBe(0);
});

test("a sign-in the system does not let the app read can be tried again, for as long as the user takes", async () => {
  let allow: ((refused: null) => void) | undefined;
  let refused = false;
  const calls: string[] = [];
  const unlock = async () => {
    if (refused) return new Promise<null>((resolve) => (allow = resolve));
    refused = true;
    return "User canceled the operation.";
  };
  const app = await openDesktop(async () => 6680, signedIn(LOCAL), { calls, auth: { "Auth.unlock": unlock } });
  if (!app) return;
  await app.waitFor("text:Your sign-in is locked");
  expect(app.count(SIGN_IN)).toBe(0);
  // A step ends, and the next begins, once nothing is pending: not before the
  // user answers. Only what is on screen can be read meanwhile.
  const pressed = app.press("label:Retry");
  await new Promise((resolve) => setTimeout(resolve, 1000));
  expect(app.texts()).toContain("Waiting for your system to let the app read your sign-in. If it asks, allow it.");
  // No request, so nothing with a time limit, has started.
  expect(calls).toEqual(Array(2).fill(`open ${LOCAL} as This computer`));
  allow!(null);
  await pressed;
  await app.waitFor("text:No assets yet");
  expect(calls).not.toContain("forget");
});

test("a sign-in the system does not let the app keep says so", async () => {
  const calls: string[] = [];
  const served = routes(LOCAL);
  const auth = nativeAuth(served, calls);
  let app;
  try {
    app = await open("./App.tsx", {
      platform: "macos",
      network: auth.network,
      modules: {
        "lumilio-desktop": { "LocalServer.start": async () => 6680, "LocalServer.stop": async () => true, "Folders.waiting": async () => null },
        "lumilio-auth": { ...auth.module, "Auth.send": async () => ({ status: 0, headers: {}, body: "", unkept: "User canceled the operation." }) },
      },
    });
  } catch (error) {
    if ((error as { code?: string }).code === "ERR_NSH_TEST_UNSUPPORTED") return;
    throw error;
  }
  await app.waitFor(SIGN_IN);
  // Also at the start, before anything is typed.
  expect(app.texts()).toContain("Your system did not let the app keep the sign-in. Allow it in the system's prompt, then try again.");
  await app.type("label:Username", "ana");
  await app.press("label:Continue");
  await app.waitFor("text:Your system did not let the app keep the sign-in. Allow it in the system's prompt, then try again.");
});

test("the macOS menu opens Settings, the Upload dialog and a section", async () => {
  const app = await openDesktop(async () => 6680, signedIn(LOCAL));
  if (!app) return;
  await app.waitFor("text:No assets yet");
  await app.keyboard.press("mod+u");
  await app.waitFor("label:Choose files");
  // The page waits under a dialog.
  await app.keyboard.press("mod+6");
  await app.wait(50);
  expect(app.shows("text:No assets yet")).toBe(true);
  await app.keyboard.press("escape");
  await app.waitFor("label:Choose files", { state: "gone" });
  await app.keyboard.press("mod+,");
  await app.waitFor("text:Appearance");
  await app.keyboard.press("mod+1");
  await app.waitFor("text:No assets yet");
});

test("the Server is asked again as soon as the computer wakes", async () => {
  let up = true;
  let asked = 0;
  const health = () => {
    asked++;
    return up ? { body: { status: "ok" } } : { status: 502, body: "" };
  };
  const app = await openDesktop(async () => 6680, { ...signedIn(LOCAL), [`GET ${LOCAL}/api/v1/health`]: health });
  if (!app) return;
  await app.waitFor("text:No assets yet");
  await app.waitUntil(() => asked === 1);
  up = false;
  await app.wake();
  await app.waitFor("text:Server not reachable");
  // The network comes up a little later: no half-minute wait for it.
  up = true;
  await app.waitFor("text:Server not reachable", { state: "gone" });
  expect(asked).toBe(3);
});

test("a wake during a read has the Server asked again when it ends", async () => {
  let asked = 0;
  const health = () => ({ body: { status: "ok" }, delay: ++asked === 1 ? 500 : 0 });
  const app = await openDesktop(async () => 6680, { ...signedIn(LOCAL), [`GET ${LOCAL}/api/v1/health`]: health });
  if (!app) return;
  await app.waitUntil(() => asked === 1);
  await app.wake();
  expect(asked).toBe(1);
  await app.waitUntil(() => asked === 2);
});

/** A library of `count` photographs, all at one place, and the map's tiles. */
const library = (count: number): Routes => {
  const id = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, "0")}`;
  const svg = { headers: { "content-type": "image/svg+xml" }, body: '<svg xmlns="http://www.w3.org/2000/svg" width="3" height="2"/>' };
  const items = Array.from({ length: count }, (_, n) => ({
    id: `media:${id(n)}`,
    type: "media_item",
    media_item: {
      media_item_id: id(n),
      media_kind: "photo",
      composition: { component_count: 1, has_raw: false, has_jpeg: true, has_live_video: false },
      primary_asset: {
        asset_id: id(n),
        content_id: id(n),
        type: "PHOTO",
        original_filename: `IMG_${n}.jpg`,
        mime_type: "image/jpeg",
        upload_time: "2026-05-01T00:00:00Z",
        taken_time: "2026-05-01T00:00:00Z",
        lifecycle_state: "active",
        status: { state: "completed" },
        owner_id: 1,
        width: 3000,
        height: 2000,
        duration: null,
        specific_metadata: {},
      },
    },
  }));
  return {
    // Two of them are left when a type is chosen.
    [`POST ${LOCAL}/api/v1/assets/list`]: ({ body }) => {
      const shown = JSON.parse(body ?? "{}").filter.type ? items.slice(0, 2) : items;
      return { body: { items: shown, limit: 50, offset: 0, total_visible: shown.length } };
    },
    [`GET ${LOCAL}/api/v1/assets/*/thumbnail*`]: svg,
    [`GET ${LOCAL}/api/v1/locations/clusters*`]: { body: { clusters: [{ cluster_id: "c1", centroid_latitude: 35, centroid_longitude: 135.7, photo_count: count }], total: 1 } },
    [`GET ${LOCAL}/api/v1/assets/map-points*`]: {
      body: { points: items.map((_, n) => ({ asset_id: id(n), gps_latitude: 35, gps_longitude: 135.7, original_filename: `IMG_${n}.jpg` })), total: count },
    },
    "GET https://tile.openstreetmap.org/*": svg,
  };
};

test("a Server that ended and is started again leaves the user where they were, though the map was open before", async () => {
  let ended: string | null = null;
  const app = await openDesktop(async () => 6680, { ...signedIn(LOCAL), ...library(6) }, { ended: async () => ended });
  if (!app) return;
  await app.waitFor("label:Photo: IMG_0.jpg");
  await app.press("label:Map");
  await app.waitFor("id:places-map");
  await app.waitFor("label:IMG_0.jpg");
  await app.press("label:Assets");
  await app.waitFor("label:Photo: IMG_0.jpg");
  ended = "lumilio-server ended: signal: 9 (SIGKILL)";
  await app.waitFor("text:The Server on this computer stopped");
  ended = null;
  await app.press("label:Retry");
  await app.waitUntil(() => app.count("text:The Server on this computer stopped") === 0);
  await app.waitFor("label:Photo: IMG_0.jpg");
  expect(app.texts().join(" ")).not.toContain("Error");
});

test("the library opens unfiltered again from another section after a type was chosen", async () => {
  const app = await openDesktop(async () => 6680, { ...signedIn(LOCAL), ...library(50) });
  if (!app) return;
  await app.waitFor("label:Photo: IMG_5.jpg");
  await app.press("text:Videos");
  await app.waitFor("label:Photo: IMG_5.jpg", { state: "gone" });
  await app.waitFor("label:Photo: IMG_1.jpg");
  await app.press("label:Albums");
  await app.waitFor("label:New album");
  await app.press("label:Assets");
  await app.waitFor("label:Photo: IMG_5.jpg");
});

test("a map that was empty shows the photographs that came since when it is opened again", async () => {
  let located = false;
  const full = library(2);
  const none = { body: { clusters: [], points: [], total: 0 } };
  const late = (route: string) => ({ [route]: () => (located ? (full[route] as object) : none) });
  const app = await openDesktop(async () => 6680, {
    ...signedIn(LOCAL),
    ...full,
    ...late(`GET ${LOCAL}/api/v1/locations/clusters*`),
    ...late(`GET ${LOCAL}/api/v1/assets/map-points*`),
  });
  if (!app) return;
  await app.waitFor("label:Photo: IMG_0.jpg");
  await app.press("label:Map");
  await app.waitFor("text:No assets have a location yet.");
  await app.press("label:Assets");
  await app.waitFor("label:Photo: IMG_0.jpg");
  located = true;
  await app.press("label:Map");
  await app.waitFor("label:IMG_1.jpg");
  expect(app.count("text:No assets have a location yet.")).toBe(0);
});

test("a map left open shows the photographs added since, where it was left", async () => {
  let count = 2;
  const route = `GET ${LOCAL}/api/v1/assets/map-points*`;
  const boxes: string[] = [];
  const app = await openDesktop(async () => 6680, {
    ...signedIn(LOCAL),
    ...library(3),
    [route]: ({ url }) => {
      boxes.push(new URL(url).searchParams.get("west")!);
      return library(count)[route] as object;
    },
  });
  if (!app) return;
  await app.press("label:Map");
  await app.waitFor("label:IMG_0.jpg");
  // It has settled on its first photographs.
  await app.wait(1000);
  const before = boxes.at(-1);
  await app.press("label:Albums");
  await app.waitFor("label:New album");
  count = 3;
  await app.press("label:Map");
  await app.waitFor("label:IMG_2.jpg");
  expect(boxes.at(-1)).toBe(before);
});
