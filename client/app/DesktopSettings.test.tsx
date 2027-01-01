// Settings, Desktop app, and choosing the Default Storage Location in first-run
// setup. The crate that runs this computer's Server is a stand-in: it takes the
// settings of each start and refuses the folders it is told to.
import { expect, open, test } from "nsh/test";
import { identity, nativeAuth, type Routes } from "./nativeAuth";

const LOCAL = "http://localhost:6680";
const REMOTE = "http://10.0.0.9:6680";
const REJECTED = "lumilio-server ended: exit status: 1\nserver exited with error: x\nstartup failure: default_storage_migration_rejected\n  - Point storage.path back";

/** What names a path on screen: `text:/` begins a regular expression. */
const path = (of: string) => `text:/^${of.replaceAll("/", "\\/")}$/`;

const ABSENT = { installed: false, running: false, models: [] };

interface Settings {
  storage?: string | null;
  lan: boolean;
  lumenNodes: string[];
}

interface Options {
  role?: string;
  server?: string;
  /** What the folder dialog gives. */
  folder?: string | (() => string);
  /** Folders the Server does not start with. */
  refuses?: string[];
  /** The Server's port at each start, the last one from then on. */
  ports?: number[];
  /** What the start with this number, from 1, waits for or fails with. */
  onStart?: (start: number) => Promise<void> | void;
  routes?: Routes;
  settings?: Settings;
  platform?: "macos" | "windows";
  /** Whether the system's firewall lets others through, as the user answers it. */
  allowsLan?: () => boolean | Promise<boolean>;
  /** Lumi on this computer; not installed by default. */
  lumi?: Record<string, unknown>;
}

const routes = (origin: string, role: string): Routes => ({
  ...identity(origin),
  [`GET ${origin}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
  [`GET ${origin}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
  [`POST ${origin}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
  [`GET ${origin}/api/v1/auth/me`]: { body: { user_id: 1, username: "ana", display_name: "", role, permissions: [], is_active: true, created_at: "", updated_at: "" } },
  [`GET ${origin}/api/v1/auth/media-token`]: { body: { token: "mt1", expires_at: "2099-01-01T00:00:00Z" } },
  [`GET ${origin}/api/v1/health`]: { body: { status: "ok" } },
  [`POST ${origin}/api/v1/assets/list`]: { body: { items: [], limit: 50, offset: 0, total_visible: 0 } },
});

// Null in a browser (--target web), which runs no desktop app.
async function openApp(options: Options = {}) {
  const origin = options.server ?? LOCAL;
  const auth = nativeAuth({ ...routes(origin, options.role ?? "admin"), ...options.routes });
  const starts: Settings[] = [];
  const ended: string[] = [];
  const stops = { count: 0 };
  let running: Settings | null = null;
  const storage: Record<string, string> = {};
  if (options.server) storage["pref:server"] = JSON.stringify(options.server);
  if (options.settings) storage["pref:localServer"] = JSON.stringify(options.settings);
  try {
    const app = await open("./App.tsx", {
      platform: options.platform ?? "macos",
      width: 1280,
      height: 1000,
      network: auth.network,
      storage,
      modules: {
        "lumilio-desktop": {
          "Lumi.state": async () => ABSENT,
          ...options.lumi,
          "LocalServer.start": async (settings: Settings) => {
            starts.push(settings);
            await options.onStart?.(starts.length);
            if (options.refuses?.includes(settings.storage ?? "")) throw new Error(REJECTED);
            running = settings;
            const ports = options.ports ?? [6680];
            return ports[Math.min(starts.length, ports.length) - 1];
          },
          "LocalServer.allowLan": async () => options.allowsLan?.() ?? true,
          "LocalServer.stop": async () => {
            stops.count++;
            running = null;
            return true;
          },
          "LocalServer.ended": async () => ended.shift() ?? null,
          "LocalServer.state": async () => running && { storage: running.storage ?? "/Users/ana/Pictures/Lumilio Photos", address: "192.168.1.5" },
          "Folders.waiting": async () => null,
          "Folders.choose": async () => (typeof options.folder === "function" ? options.folder() : (options.folder ?? null)),
        },
        "lumilio-auth": auth.module,
      },
    });
    return { app, starts, ended, stops, crash: () => void (running = null) };
  } catch (error) {
    if ((error as { code?: string }).code === "ERR_NSH_TEST_UNSUPPORTED") return null;
    throw error;
  }
}

async function openSettings(options: Options = {}) {
  const opened = await openApp(options);
  if (!opened) return null;
  await opened.app.waitFor("text:No assets yet");
  await opened.app.press("label:Settings");
  await opened.app.press("label:Desktop app");
  await opened.app.waitFor("text:Open at login");
  return opened;
}

test("sharing on the local network restarts the Server and shows its address", async () => {
  const opened = await openSettings();
  if (!opened) return;
  const { app, starts } = opened;
  expect(starts).toEqual([{ lan: false, lumenNodes: [] }]);
  expect(app.count("label:QR code of the address")).toBe(0);
  await app.press("label:Share on the local network");
  await app.waitFor("text:http://192.168.1.5:6680");
  expect(app.count("label:QR code of the address")).toBe(1);
  expect(starts.slice(1)).toEqual([{ lan: true, lumenNodes: [] }]);
  await app.press("label:Share on the local network");
  await app.waitFor("text:http://192.168.1.5:6680", { state: "gone" });
  expect(starts.at(-1)).toEqual({ lan: false, lumenNodes: [] });
});

test("without the permission for the firewall the Server stays as it is, and says why", async () => {
  const answers = [false, "netsh ended with 1", true];
  let asked = 0;
  const opened = await openSettings({
    platform: "windows",
    allowsLan: () => {
      asked++;
      const answer = answers.shift();
      if (typeof answer === "string") throw new Error(answer);
      return answer!;
    },
  });
  if (!opened) return;
  const { app, starts } = opened;
  expect(app.texts().join(" ")).toContain("Windows asks once for an administrator");
  await app.press("label:Share on the local network");
  await app.waitFor("text:This Server is not shared");
  expect(app.texts().join(" ")).toContain("choose Yes when Windows asks");
  await app.press("label:Share on the local network");
  await app.waitFor("text:/netsh ended with 1/");
  expect(starts).toHaveLength(1);
  await app.press("label:Share on the local network");
  await app.waitFor("text:http://192.168.1.5:6680");
  expect(app.count("text:This Server is not shared")).toBe(0);
  expect(starts.slice(1)).toEqual([{ lan: true, lumenNodes: [] }]);
  // Nothing is asked to end it.
  await app.press("label:Share on the local network");
  await app.waitFor("text:http://192.168.1.5:6680", { state: "gone" });
  expect(starts.at(-1)).toEqual({ lan: false, lumenNodes: [] });
  expect(asked).toBe(3);
});

test("the Server runs as before while Windows asks", async () => {
  let answer: (allowed: boolean) => void = () => {};
  const answered = new Promise<boolean>((resolve) => (answer = resolve));
  let ask = () => {};
  const asked = new Promise<void>((resolve) => (ask = resolve));
  const opened = await openSettings({ platform: "windows", allowsLan: () => (ask(), answered) });
  if (!opened) return;
  const { app, starts } = opened;
  const pressed = app.press("label:Share on the local network");
  await asked;
  expect(app.texts()).toContain("The Server is running");
  for (const control of ["Share on the local network", "Choose Folder…", "Restart"]) expect(app.enabled(`label:${control}`)).toBe(false);
  answer(true);
  await pressed;
  await app.waitFor("text:http://192.168.1.5:6680");
  expect(starts).toHaveLength(2);
});

test("a Server that ends while Windows asks is started again as it was", async () => {
  let opened: Awaited<ReturnType<typeof openSettings>> = null;
  opened = await openSettings({
    platform: "windows",
    allowsLan: () => {
      opened!.crash();
      return false;
    },
  });
  if (!opened) return;
  const { app, starts } = opened;
  await app.press("label:Share on the local network");
  await app.waitFor("text:This Server is not shared");
  await app.waitFor("text:The Server is running");
  expect(starts.slice(1)).toEqual([{ lan: false, lumenNodes: [] }]);
});

test("Shared links says who can open them", async () => {
  const link = {
    share_id: "s1",
    title: "Trip",
    status: "active",
    token: "abc",
    allow_download: false,
    asset_count: 1,
    created_at: "2025-03-01T00:00:00Z",
    include_originals: false,
    source_kind: "asset_snapshot",
    updated_at: "2025-03-01T00:00:00Z",
    view_count: 0,
  };
  for (const [lan, reach] of [
    [false, "the link opens only on this computer."],
    [true, "the link opens only on your local network"],
  ] as const) {
    const opened = await openApp({ settings: { lan, lumenNodes: [] }, routes: { [`GET ${LOCAL}/api/v1/share-links`]: { body: { items: [link] } } } });
    if (!opened) return;
    await opened.app.waitFor("text:No assets yet");
    await opened.app.press("label:Utilities");
    await opened.app.press("label:Shared links");
    await opened.app.waitFor("text:Trip");
    await opened.app.waitUntil(() => opened.app.texts().some((text) => text.includes(reach)));
  }
});

test("what was set is used from the start", async () => {
  const settings = { storage: "/Volumes/Photos", lan: true, lumenNodes: ["jetson.local:50051"] };
  const opened = await openSettings({ settings });
  if (!opened) return;
  expect(opened.starts).toEqual([settings]);
  await opened.app.waitFor(path("/Volumes/Photos"));
});

test("a folder the Server does not start with is taken back", async () => {
  const opened = await openSettings({ folder: "/Users/ana/Desktop", refuses: ["/Users/ana/Desktop"] });
  if (!opened) return;
  const { app, starts } = opened;
  await app.waitFor(path("/Users/ana/Pictures/Lumilio Photos"));
  await app.press("label:Choose Folder…");
  await app.waitFor("text:The Server didn't start with this, so it runs as before");
  expect(app.texts().join(" ")).toContain("This folder can't become the Default Storage Location.");
  expect(starts.slice(1)).toEqual([
    { storage: "/Users/ana/Desktop", lan: false, lumenNodes: [] },
    { lan: false, lumenNodes: [] },
  ]);
  // Not kept: the next start is without it, too.
  await app.press("label:Restart");
  await app.waitUntil(() => starts.length === 4);
  expect(starts.at(-1)).toEqual({ lan: false, lumenNodes: [] });
});

test("no other change can be made during one", async () => {
  let goOn = () => {};
  const held = new Promise<void>((resolve) => (goOn = resolve));
  let begin = () => {};
  const started = new Promise<void>((resolve) => (begin = resolve));
  const opened = await openSettings({ onStart: (start) => (start === 2 ? (begin(), held) : undefined) });
  if (!opened) return;
  const { app, starts } = opened;
  // The step ends once nothing is pending: meanwhile the screen can only be read.
  const pressed = app.press("label:Share on the local network");
  await started;
  expect(app.texts()).toContain("Starting the Server on this computer…");
  for (const control of ["Share on the local network", "Choose Folder…", "Lumi address", "Restart"]) expect(app.enabled(`label:${control}`)).toBe(false);
  goOn();
  await pressed;
  await app.waitFor("text:http://192.168.1.5:6680");
  expect(app.enabled("label:Restart")).toBe(true);
  expect(starts).toHaveLength(2);
});

test("a Server that starts neither with a change nor as before is started again by Retry", async () => {
  let broken = false;
  const opened = await openSettings({
    onStart: () => {
      if (broken) throw new Error("no room");
    },
  });
  if (!opened) return;
  const { app, starts } = opened;
  broken = true;
  await app.press("label:Share on the local network");
  await app.waitFor("text:no room");
  expect(starts).toHaveLength(3);
  broken = false;
  await app.press("label:Retry");
  await app.waitFor("label:Retry", { state: "gone" });
  expect(starts.slice(1).map((settings) => settings.lan)).toEqual([true, false, false]);
});

test("a Server that misses its folder at the start takes another, and keeps none it refuses", async () => {
  const folders = ["/Users/ana/Desktop", "/Volumes/Photos"];
  const opened = await openApp({ settings: { storage: "/Volumes/Gone", lan: false, lumenNodes: [] }, refuses: ["/Volumes/Gone", "/Users/ana/Desktop"], folder: () => folders.shift()! });
  if (!opened) return;
  const { app, starts } = opened;
  await app.press("label:Choose Another Folder…");
  await app.waitUntil(() => starts.length === 2);
  await app.press("label:Retry");
  await app.waitUntil(() => starts.length === 3);
  await app.press("label:Choose Another Folder…");
  await app.waitFor("text:No assets yet");
  expect(starts.map((settings) => settings.storage)).toEqual(["/Volumes/Gone", "/Users/ana/Desktop", "/Volumes/Gone", "/Volumes/Photos"]);
});

test("a Server that ends by itself is said, and started again by Retry", async () => {
  const opened = await openSettings({ settings: { lan: true, lumenNodes: [] } });
  if (!opened) return;
  const { app, starts, ended } = opened;
  ended.push("lumilio-server ended: signal: 9 (SIGKILL)");
  await app.waitFor("text:The Server on this computer stopped");
  expect(app.texts().join(" ")).toContain("signal: 9 (SIGKILL)");
  expect(app.count("label:Show the Server's logs")).toBe(1);
  expect(app.count("label:Choose Another Folder…")).toBe(0);
  await app.press("label:Retry");
  await app.waitFor("label:Retry", { state: "gone" });
  expect(starts.map((settings) => settings.lan)).toEqual([true, true]);
});

test("closing the window leaves a shared Server running", async () => {
  const opened = await openApp({ settings: { lan: true, lumenNodes: [] }, platform: "windows" });
  if (!opened) return;
  const { app, starts, stops } = opened;
  await app.waitFor("text:No assets yet");
  const main = app["window"]("main");
  await main.pressClose();
  expect(main.state()).toMatchObject({ visible: false });
  expect(starts).toHaveLength(1);
  expect(stops.count).toBe(0);
});

test("closing the window quits where nothing else shows the app", async () => {
  const opened = await openApp({ platform: "windows" });
  if (!opened) return;
  const { app, stops } = opened;
  await app.waitFor("text:No assets yet");
  const main = app["window"]("main");
  await main.pressClose();
  await app.waitUntil(() => stops.count === 1);
});

test("no folder chosen changes nothing", async () => {
  const opened = await openSettings();
  if (!opened) return;
  await opened.app.press("label:Choose Folder…");
  expect(opened.starts).toHaveLength(1);
});

test("a Lumi address gets its port, and an empty one takes it away", async () => {
  const opened = await openSettings();
  if (!opened) return;
  const { app, starts } = opened;
  await app.type("label:Lumi address", "http://jetson");
  await app.press("label:Save");
  await app.waitFor("text:Enter an address such as 192.168.1.20:50051.");
  expect(starts).toHaveLength(1);
  await app.clear("label:Lumi address");
  await app.type("label:Lumi address", "jetson.local");
  await app.press("label:Save");
  await app.waitUntil(() => starts.length === 2);
  expect(starts[1].lumenNodes).toEqual(["jetson.local:50051"]);
  await app.clear("label:Lumi address");
  await app.press("label:Save");
  await app.waitUntil(() => starts.length === 3);
  expect(starts[2].lumenNodes).toEqual([]);
});

test("this computer's Server is an administrator's to set", async () => {
  const opened = await openSettings({ role: "user" });
  if (!opened) return;
  expect(opened.app.count("label:Share on the local network")).toBe(0);
  expect(opened.app.count("label:Change Server")).toBe(1);
});

test("with another Server only that and the start at login are set here", async () => {
  const opened = await openSettings({ server: REMOTE });
  if (!opened) return;
  const { app, starts } = opened;
  expect(starts).toEqual([]);
  expect(app.texts()).toContain(REMOTE);
  expect(app.count("label:Share on the local network")).toBe(0);
  await app.press("label:Change Server");
  await app.waitFor("label:Use the Server on this computer");
});

test("first-run setup takes another folder before the Primary Repository is made", async () => {
  let primary = "/Users/ana/Pictures/Lumilio Photos";
  const opened = await openApp({
    folder: "/Volumes/Photos",
    routes: {
      [`GET ${LOCAL}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: false, runtime_state: "setup_required" } },
      [`GET ${LOCAL}/api/v1/setup/primary-target`]: () => {
        const body = { default_storage: { state: "ready", path: primary }, native_host: true, target: { state: "available", actions: ["create"], assessment: { token: "a", risks: [] } } };
        primary = "/Volumes/Photos";
        return { body };
      },
    },
  });
  if (!opened) return;
  const { app, starts } = opened;
  await app.waitFor(path("/Users/ana/Pictures/Lumilio Photos"));
  await app.press("label:Choose Another Folder…");
  await app.waitFor(path("/Volumes/Photos"));
  expect(starts.at(-1)).toEqual({ storage: "/Volumes/Photos", lan: false, lumenNodes: [] });
});

test("first-run setup says why another folder is not used, whatever the one there is", async () => {
  const opened = await openApp({
    folder: "/Volumes/Photos",
    refuses: ["/Volumes/Photos"],
    routes: {
      [`GET ${LOCAL}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: false, runtime_state: "setup_required" } },
      [`GET ${LOCAL}/api/v1/setup/primary-target`]: {
        body: {
          default_storage: { state: "ready", path: "/Users/ana/Pictures/Lumilio Photos" },
          native_host: true,
          target: { state: "nonempty_unmarked", actions: [], assessment: { token: "a", risks: [] } },
        },
      },
    },
  });
  if (!opened) return;
  await opened.app.press("label:Choose Another Folder…");
  await opened.app.waitFor("text:/This folder can't become the Default Storage Location/");
});

const CHOSEN = { siglip: true, siglipModel: "siglip2-base-patch16-224", face: true, ocr: true, bioclip: false, region: "other", runtime: "metal", cacheDir: "/Users/ana/.lumi/cache" };
const PLAN = { unchanged: false, downloadBytes: 900 * 1024 * 1024, memoryBytes: 2 * 1024 ** 3, reindex: false, warnings: ["firewall"], blocking: [] };

test("Lumi is installed, set up and started", async () => {
  let state: Record<string, unknown> = ABSENT;
  const calls: unknown[] = [];
  const opened = await openSettings({
    lumi: {
      "Lumi.state": async () => state,
      "Lumi.install": async (language: string) => {
        calls.push(["install", language]);
        state = { ...ABSENT, installed: true };
      },
      "Lumi.plan": async (_language: string, settings: object) => {
        calls.push(["plan", settings]);
        return PLAN;
      },
      "Lumi.apply": async (_language: string, settings: object, start: boolean) => {
        calls.push(["apply", settings, start]);
        const model = { id: "siglip2-base-patch16-224", capability: "siglip", phase: "downloading", bytesDone: 100 * 1024 * 1024, bytesTotal: 800 * 1024 * 1024 };
        state = { installed: true, settings: CHOSEN, running: true, phase: "starting", version: "0.1.4", models: [model] };
      },
    },
  });
  if (!opened) return;
  const { app } = opened;
  await app.press("label:Install");
  await app.waitFor("text:Install Lumi on this computer?");
  expect(calls).toEqual([]);
  await app.press("role:alertdialog >> label:Install");
  await app.waitFor("text:Set up Lumi");
  await app.press("label:BioCLIP Species Recognition");
  await app.press("label:Continue");
  await app.waitFor("text:/Download: 900 MB/");
  expect(app.texts().join(" ")).toContain("lumid may accept connections");
  await app.press("label:Save and Start");
  await app.waitFor("text:Downloading 100 MB of 800 MB");
  const settings = { ...CHOSEN, bioclip: true, runtime: "auto" } as Record<string, unknown>;
  delete settings.cacheDir;
  expect(calls).toEqual([
    ["install", "en"],
    ["plan", settings],
    ["apply", settings, true],
  ]);
  expect(app.texts()).toContain("lumid 0.1.4");
});

test("a change Lumi refuses can be corrected, and one while it does not run only saves", async () => {
  const applied: unknown[] = [];
  const opened = await openSettings({
    lumi: {
      "Lumi.state": async () => ({ installed: true, settings: CHOSEN, running: false, models: [] }),
      "Lumi.plan": async (_language: string, settings: { ocr: boolean; bioclip: boolean }) => {
        if (!settings.ocr) throw new Error("the cache is in use");
        return { ...PLAN, blocking: settings.bioclip ? ["disk_full"] : [] };
      },
      "Lumi.apply": async (...call: unknown[]) => void applied.push(call),
    },
  });
  if (!opened) return;
  const { app } = opened;
  await app.waitFor("text:Not running");
  await app.press("label:Change…");
  await app.press("label:OCR Text Recognition");
  await app.press("label:Continue");
  await app.waitFor("text:the cache is in use");
  await app.press("label:OCR Text Recognition");
  await app.press("label:BioCLIP Species Recognition");
  await app.press("label:Continue");
  await app.waitFor("text:There is not enough free disk space for the models.");
  expect(app.enabled("role:dialog >> label:Save")).toBe(false);
  await app.press("label:BioCLIP Species Recognition");
  await app.press("label:Continue");
  await app.press("role:dialog >> label:Save");
  await app.waitUntil(() => app.count("role:dialog") === 0);
  expect(applied).toEqual([["en", CHOSEN, false]]);
});

test("Lumi is started, stopped and updated, and says why it could not", async () => {
  let running = false;
  const opened = await openSettings({
    server: REMOTE,
    role: "user",
    lumi: {
      "Lumi.state": async () => ({ installed: true, settings: CHOSEN, running, phase: running ? "ready" : undefined, version: "0.1.4", models: [] }),
      "Lumi.start": async () => void (running = true),
      "Lumi.stop": async () => void (running = false),
      "Lumi.logs": async () => "INFO lumid listening",
      "Lumi.update": async () => {
        throw new Error("no connection to lumi.lumilio.org");
      },
    },
  });
  if (!opened) return;
  const { app } = opened;
  await app.press("label:Start");
  await app.waitFor("text:Running");
  await app.press("label:Stop");
  await app.waitFor("text:Not running");
  await app.press("label:Update");
  await app.waitFor("text:no connection to lumi.lumilio.org");
  await app.press("label:Show");
  await app.waitFor("text:INFO lumid listening");
});

test("on a Windows without the Visual C++ runtime, Lumi's setup says what to install", async () => {
  const opened = await openSettings({
    platform: "windows",
    lumi: {
      "Lumi.state": async () => ({ ...ABSENT, installed: true }),
      "Lumi.plan": async () => {
        throw new Error("visual_c_missing");
      },
    },
  });
  if (!opened) return;
  const { app } = opened;
  await app.press("label:Choose…");
  await app.press("label:Continue");
  await app.waitFor("text:/Microsoft Visual C\\+\\+ Redistributable/");
});

test("a first start that fails is tried again, not only saved", async () => {
  let state: Record<string, unknown> = { ...ABSENT, installed: true };
  const starts: boolean[] = [];
  const opened = await openSettings({
    lumi: {
      "Lumi.state": async () => state,
      "Lumi.plan": async () => PLAN,
      "Lumi.apply": async (_language: string, _settings: object, start: boolean) => {
        starts.push(start);
        // Lumi keeps the settings it did not start with when there were none before.
        state = { installed: true, settings: CHOSEN, running: starts.length > 1, phase: "ready", models: [] };
        if (starts.length === 1) throw new Error("lumid exited during startup");
      },
    },
  });
  if (!opened) return;
  const { app } = opened;
  expect(app.count("text:Lumi log")).toBe(0);
  await app.press("label:Choose…");
  await app.press("label:Continue");
  await app.press("label:Save and Start");
  await app.waitFor("text:lumid exited during startup");
  await app.waitFor("text:Not running");
  await app.press("label:Save and Start");
  await app.waitFor("text:Running");
  expect(app.count("text:lumid exited during startup")).toBe(0);
  expect(starts).toEqual([true, true]);
});
