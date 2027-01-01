// Folders on the computer that runs the Server: asked for on the Storage page,
// chosen in the desktop app. The crate that asks the system and talks to the
// Server's host interface is a stand-in, as is the Server's side of a task.
import { expect, open, test, type App } from "nsh/test";
import { identity, nativeAuth, type Routes } from "./nativeAuth";

const LOCAL = "http://localhost:6680";
const REMOTE = "http://10.0.0.9:6680";
const INSTANCE = "urn:lumilio:problem:0123456789abcdef0123456789abcdef";

interface Waiting {
  id: string;
  requestId: string;
  nonce: string;
  kind: string;
  actor: string;
  name: string;
  target: string;
}
type Status = "pending" | "running" | "needs_decision" | "succeeded" | "failed" | "cancelled" | "expired";

interface Options {
  /** What the folder dialog gives; `null`: none. */
  folder?: string | null;
  /** Instead of a folder dialog, this error. */
  broken?: string;
  outcome?: Status;
  result?: object;
  problem?: object;
  /** How a decision ends; the Server answers a Problem unless the task succeeded. */
  decided?: { status: Status; result?: object }[];
  /** How often an approval does not reach the Server. */
  deaf?: number;
}

/** The Server's tasks, and the crate that tells the app of them. */
function tasks(options: Options = {}) {
  const waiting: Waiting[] = [];
  const status = new Map<string, Status>();
  const calls: string[] = [];
  const bodies: Record<string, unknown>[] = [];
  let version = 1;
  const add = (task: Partial<Waiting> & { kind: string; requestId: string }) => {
    const id = `t-${status.size + 1}`;
    waiting.push({ id, nonce: `nonce of ${id}`, actor: "Ann", name: "", target: "", ...task });
    status.set(id, "pending");
    version++;
    return id;
  };
  /** The Server drops an expired task without a new version. */
  const expire = (id: string) => {
    status.set(id, "expired");
    waiting.splice(0, waiting.length, ...waiting.filter((task) => task.id !== id));
  };
  const settle = (id: string, next: Status) => {
    status.set(id, next);
    waiting.splice(0, waiting.length, ...waiting.filter((task) => task.id !== id));
    version++;
  };
  const dto = (id: string) => ({
    id,
    request_id: "r",
    kind: String(bodies.at(-1)?.kind ?? ""),
    actor: "web:user:1",
    status: status.get(id),
    created_at: "2025-03-10T10:00:00Z",
    updated_at: "2025-03-10T10:00:00Z",
    expires_at: "2099-01-01T00:00:00Z",
    ...(status.get(id) === "needs_decision" || status.get(id) === "succeeded" ? { result: options.result ?? { name: "Archive" } } : {}),
    ...(status.get(id) === "failed" ? { problem: options.problem } : {}),
  });
  const conflict = { status: 409, headers: { "content-type": "application/problem+json" }, body: { type: "about:blank", status: 409, instance: INSTANCE } };
  const idIn = (url: string) => url.split("/native-tasks/")[1].split("/")[0];
  const routes = (origin: string): Routes => ({
    [`GET ${origin}/api/v1/storage/native-capability`]: { body: { available: true } },
    [`GET ${origin}/api/v1/storage/native-tasks`]: { body: [] },
    [`POST ${origin}/api/v1/storage/native-tasks`]: (request) => {
      const body = JSON.parse(request.body ?? "{}") as Record<string, unknown>;
      bodies.push(body);
      const key = Object.entries(request.headers as Record<string, string>).find(([name]) => name.toLowerCase() === "idempotency-key")![1];
      return { body: dto(add({ kind: String(body.kind), requestId: key })) };
    },
    [`POST ${origin}/api/v1/storage/native-tasks/*/cancel`]: (request) => {
      if (!["pending", "needs_decision"].includes(status.get(idIn(request.url))!)) return conflict;
      settle(idIn(request.url), "cancelled");
      return { body: dto(idIn(request.url)) };
    },
    [`POST ${origin}/api/v1/storage/native-tasks/*/resolve`]: (request) => {
      bodies.push(JSON.parse(request.body ?? "{}") as Record<string, unknown>);
      const next = options.decided?.shift() ?? { status: "succeeded", result: { name: "Archive" } };
      status.set(idIn(request.url), next.status);
      options.result = next.result;
      return next.status === "succeeded" ? { body: dto(idIn(request.url)) } : conflict;
    },
    [`GET ${origin}/api/v1/storage/native-tasks/*`]: (request) => ({ body: dto(idIn(request.url)) }),
  });
  const folders = {
    "Folders.waiting": async () => {
      side.watched = true;
      return { version, tasks: [...waiting] };
    },
    "Folders.choose": async (title: string) => {
      calls.push(`choose: ${title}`);
      if (options.broken) throw new Error(options.broken);
      return options.folder === undefined ? "/Volumes/Archive" : options.folder;
    },
    "Folders.approve": async (id: string, nonce: string, folder: string) => {
      calls.push(`approve ${id} with ${nonce}: ${folder}`);
      if (options.deaf) {
        options.deaf--;
        throw new Error("connection reset");
      }
      settle(id, options.outcome ?? "succeeded");
      return options.outcome ?? "succeeded";
    },
    "Folders.decline": async (id: string) => {
      calls.push(`decline ${id}`);
      settle(id, "cancelled");
    },
  };
  const side = { add, settle, expire, calls, bodies, routes, folders, watched: false };
  return side;
}

const location = { id: "loc-x", name: "Archive", kind: "external", can_remove: false, files_preserved: true, repository_count: 0, actions: ["reconnect"], unavailable_actions: [] };
const library = (origin: string): Routes => ({
  [`GET ${origin}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
  [`GET ${origin}/api/v1/auth/browser-capabilities`]: { body: { insecure_transport: false, passkey_available: false } },
  [`GET ${origin}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
  [`POST ${origin}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
  [`GET ${origin}/api/v1/auth/me`]: { body: { user_id: 1, username: "admin", display_name: "", role: "admin", permissions: [], is_active: true, created_at: "", updated_at: "" } },
  [`GET ${origin}/api/v1/auth/media-token`]: { body: { token: "mt1", expires_at: "2099-01-01T00:00:00Z" } },
  [`GET ${origin}/api/v1/health`]: { body: { status: "ok" } },
  [`POST ${origin}/api/v1/assets/list`]: { body: { items: [], limit: 50, offset: 0, total_visible: 0 } },
  [`GET ${origin}/api/v1/storage/diagnostics`]: { body: { items: [] } },
  [`GET ${origin}/api/v1/storage/view`]: { body: { observed_at: "2025-03-10T10:00:00Z", capacity_groups: [], storage_locations: [location], repositories: [] } },
  [`GET ${origin}/api/v1/storage/candidates`]: { body: { candidates: [] } },
});

/** The desktop app, signed in to this computer's Server or `server`; null with --target web, which has no desktop app. */
async function openDesktop(side: ReturnType<typeof tasks>, server?: string) {
  const origin = server ?? LOCAL;
  const auth = nativeAuth(library(origin));
  let app: App;
  try {
    app = await open("./App.tsx", {
      platform: "macos",
      width: 1400,
      height: 1000,
      storage: server ? { "pref:server": JSON.stringify(server) } : {},
      network: { ...auth.network, ...identity(origin), ...side.routes(origin) },
      modules: {
        "lumilio-desktop": { "LocalServer.start": async () => 6680, "LocalServer.stop": async () => true, ...side.folders },
        "lumilio-auth": auth.module,
      },
    });
  } catch (error) {
    if ((error as { code?: string }).code === "ERR_NSH_TEST_UNSUPPORTED") return null;
    throw error;
  }
  await app.waitFor("text:No assets yet");
  return app;
}

async function openWeb(routes: Routes) {
  const options = { platform: "web" as const, width: 1400, height: 1000, network: { ...library("*"), ...routes } };
  try {
    return await open("./App.tsx", { ...options, host: { handlers: { "locks.acquire": "1", "locks.release": null } } });
  } catch (error) {
    if ((error as { code?: string }).code !== "ERR_NSH_TEST_UNSUPPORTED") throw error;
    return await open("./App.tsx", options);
  }
}

async function storage(app: App) {
  await app.press("label:Settings");
  await app.press("label:Storage");
  await app.waitFor("text:Archive");
}

test("adding a Storage Location in the app asks only for the folder", async () => {
  const side = tasks();
  const app = await openDesktop(side);
  if (!app) return;
  await storage(app);
  await app.press("label:More storage actions");
  await app.press("label:Add Storage Location");
  await app.waitFor("text:The Storage Location Archive was added.");
  expect(side.calls).toEqual(["choose: Choose a folder for the new Storage Location", "approve t-1 with nonce of t-1: /Volumes/Archive"]);
  expect(side.bodies).toEqual([{ kind: "authorize_storage_location" }]);
  await app.waitUntil(() => app.count("role:dialog") === 0);
});

test("choosing no folder takes the request back and says nothing", async () => {
  const side = tasks({ folder: null });
  const app = await openDesktop(side);
  if (!app) return;
  await storage(app);
  await app.press("label:More storage actions");
  await app.press("label:Add Storage Location");
  await app.waitUntil(() => side.calls.includes("decline t-1") && app.count("role:dialog") === 0);
  expect(side.calls.some((call) => call.startsWith("approve"))).toBe(false);
});

test("reconnecting names the Storage Location that moved", async () => {
  const side = tasks();
  const app = await openDesktop(side);
  if (!app) return;
  await storage(app);
  await app.press("label:Actions for Archive");
  await app.press("label:Reconnect Storage Location");
  await app.waitFor("text:The Storage Location Archive is reconnected.");
  expect(side.bodies).toEqual([{ kind: "locate_storage_location", storage_location_id: "loc-x" }]);
});

test("opening a Repository elsewhere says what its folder needs when it fails", async () => {
  const side = tasks({
    outcome: "failed",
    problem: { type: "https://lumilio.org/problems/storage/host-action-failed", instance: INSTANCE, retryable: true },
  });
  const app = await openDesktop(side);
  if (!app) return;
  await storage(app);
  await app.press("label:More storage actions");
  await app.press("label:Open existing Repository");
  await app.press("label:Choose another folder…");
  await app.waitFor("text:The folder request could not be completed.");
  expect(app.texts()).toContain("If the Repository is not directly inside a Storage Location, add the folder around it first.");
  await app.press("role:dialog >> label:Close >> nth=1");
  await app.waitUntil(() => app.count("role:dialog") === 0);
});

test("a request from elsewhere is answered before any folder dialog", async () => {
  const side = tasks();
  const app = await openDesktop(side);
  if (!app) return;
  const main = app["window"]("main");
  await main.pressClose();
  expect(main.state()).toMatchObject({ visible: false });
  side.add({ kind: "authorize_storage_location", requestId: "of a browser", name: "Archive" });
  await app.waitFor("text:Ann wants to add the Storage Location Archive on this computer.");
  expect(main.state()).toMatchObject({ visible: true });
  expect(side.calls).toEqual([]);
  // A second one waits for its turn.
  side.add({ kind: "locate_repository", requestId: "of another", target: "Family", actor: "" });
  await app.press("label:Decline");
  await app.waitFor("text:An administrator wants to reconnect the Repository Family to a folder on this computer.");
  await app.waitUntil(() => side.calls.length === 1);
  expect(side.calls).toEqual(["decline t-1"]);
  await app.press("label:Choose Folder…");
  await app.waitUntil(() => side.calls.length === 3);
  expect(side.calls.slice(1)).toEqual(["choose: Choose where the Repository is now", "approve t-2 with nonce of t-2: /Volumes/Archive"]);
  await app.waitUntil(() => app.count("role:dialog") === 0);
});

test("a request taken back is not asked about any more", async () => {
  const side = tasks();
  const app = await openDesktop(side);
  if (!app) return;
  const id = side.add({ kind: "open_repository", requestId: "of a browser" });
  await app.waitFor("text:Ann wants to open an existing Repository on this computer.");
  side.settle(id, "cancelled");
  await app.waitUntil(() => app.count("role:dialog") === 0);
  expect(side.calls).toEqual([]);
});

test("a request that expires leaves the screen", async () => {
  const side = tasks();
  const app = await openDesktop(side);
  if (!app) return;
  const id = side.add({ kind: "open_repository", requestId: "of a browser" });
  await app.waitFor("text:Ann wants to open an existing Repository on this computer.");
  side.expire(id);
  await app.waitUntil(() => app.count("role:dialog") === 0);
});

test("a folder the Server did not hear of is asked for again", async () => {
  const side = tasks({ deaf: 1 });
  const app = await openDesktop(side);
  if (!app) return;
  side.add({ kind: "authorize_storage_location", requestId: "of a browser" });
  await app.waitFor("label:Choose Folder…");
  await app.press("label:Choose Folder…");
  await app.waitUntil(() => side.calls.length === 2);
  await app.waitFor("label:Choose Folder…");
  await app.press("label:Choose Folder…");
  await app.waitUntil(() => side.calls.length === 4 && app.count("role:dialog") === 0);
});

test("a folder dialog that cannot open says why, and the request is taken back", async () => {
  const side = tasks({ broken: "no file chooser" });
  const app = await openDesktop(side);
  if (!app) return;
  await storage(app);
  await app.press("label:More storage actions");
  await app.press("label:Add Storage Location");
  await app.waitFor("text:no file chooser");
  expect(app.texts()).toContain("No folder could be chosen");
  await app.waitUntil(() => side.calls.at(-1) === "decline t-1");
  await app.press("role:dialog >> label:Close >> nth=1");
  await app.waitUntil(() => app.count("role:dialog") === 0);
});

test("with another computer's Server the app has no folders to offer", async () => {
  const side = tasks();
  const app = await openDesktop(side, REMOTE);
  if (!app) return;
  await storage(app);
  expect(side.watched).toBe(false);
  await app.press("label:More storage actions");
  expect(app.count("label:Open existing Repository")).toBe(1);
  expect(app.count("label:Add Storage Location")).toBe(0);
});

test("a browser sends the request, waits, and decides what the folder puts up", async () => {
  const side = tasks({ result: RISK });
  const app = await openWeb(side.routes("*"));
  await storage(app);
  await app.press("label:More storage actions");
  await app.press("label:Add Storage Location");
  await app.type("label:Location name", "Archive");
  await app.press("label:Send Request");
  await app.waitFor("text:Agree in the desktop app on the computer that runs Lumilio, then choose the folder there.");
  expect(side.bodies).toEqual([{ kind: "authorize_storage_location", name: "Archive" }]);
  side.settle("t-1", "needs_decision");
  await app.waitFor("text:Confirm this folder's risks to continue. Nothing is written until then.");
  await app.press("role:dialog >> role:checkbox");
  await app.press("label:Confirm and continue");
  await app.waitFor("text:The Storage Location Archive was added.");
  expect(side.bodies[1]).toEqual({ resolution: "confirm_risk", acknowledged_risks: ["removable_storage"] });
});

const RISK = { conflict: { type: "storage_risk", risk_warnings: ["removable_storage"], allowed_resolutions: ["confirm_risk"] } };
const IDENTITY = { conflict: { type: "repository_identity", allowed_resolutions: ["update_location", "add_separate"] } };

/** A browser whose request is stopped at the risk of its folder. */
async function atTheRisk(side: ReturnType<typeof tasks>) {
  const app = await openWeb(side.routes("*"));
  await storage(app);
  await app.press("label:More storage actions");
  await app.press("label:Add Storage Location");
  await app.press("label:Send Request");
  await app.waitFor("text:Agree in the desktop app on the computer that runs Lumilio, then choose the folder there.");
  side.settle("t-1", "needs_decision");
  await app.waitFor("role:dialog >> role:checkbox");
  await app.press("role:dialog >> role:checkbox");
  return app;
}

test("a moved disk is two questions: its risk, then whose it is", async () => {
  const side = tasks({ result: RISK, decided: [{ status: "needs_decision", result: IDENTITY }] });
  const app = await atTheRisk(side);
  await app.press("label:Confirm and continue");
  await app.waitFor("text:This identity is already registered");
  // What was ticked for the risk says nothing about a copy.
  expect(String(app.accessibility("role:dialog >> role:checkbox")?.checked)).toBe("false");
  await app.press("label:Use as moved original");
  await app.waitFor("text:The Storage Location Archive was added.");
  expect(side.bodies.at(-1)).toEqual({ resolution: "update_location" });
});

test("a decision whose folder then fails ends the request", async () => {
  const side = tasks({
    result: RISK,
    decided: [{ status: "failed" }],
    problem: { type: "https://lumilio.org/problems/storage/host-action-failed", instance: INSTANCE, retryable: true },
  });
  const app = await atTheRisk(side);
  await app.press("label:Confirm and continue");
  await app.waitFor("text:The folder request could not be completed.");
  expect(app.count("label:Confirm and continue")).toBe(0);
  await app.press("role:dialog >> label:Close >> nth=1");
  await app.waitUntil(() => app.count("role:dialog") === 0);
});

test("a question nobody answers in time says it expired", async () => {
  const side = tasks({ result: RISK });
  const app = await atTheRisk(side);
  side.expire("t-1");
  await app.waitFor("text:The request expired before a folder was chosen. Nothing was changed.");
});

test("closing the dialog takes a browser's request back", async () => {
  const side = tasks();
  const app = await openWeb(side.routes("*"));
  await storage(app);
  await app.press("label:More storage actions");
  await app.press("label:Add Storage Location");
  await app.press("label:Send Request");
  await app.waitFor("text:Agree in the desktop app on the computer that runs Lumilio, then choose the folder there.");
  await app.press("role:dialog >> label:Cancel");
  await app.waitUntil(() => app.count("role:dialog") === 0);
  await app.press("label:More storage actions");
  expect(app.count("label:Add Storage Location")).toBe(1);
});

test("a Server without a desktop app offers none of it", async () => {
  const app = await openWeb({ "GET */api/v1/storage/native-capability": { body: { available: false } } });
  await storage(app);
  await app.press("label:More storage actions");
  expect(app.count("label:Open existing Repository")).toBe(1);
  expect(app.count("label:Add Storage Location")).toBe(0);
});
