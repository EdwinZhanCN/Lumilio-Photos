// The desktop app's own port: the server packaged with it, run as a child
// process by ext/lumilio-desktop, and Lumi, which that crate installs and
// controls but which runs by itself. That crate is linked on the desktops only,
// so it loads behind `desktop`.
import { platform } from "nsh";
import type { FolderTask, LocalServerSettings, LocalServerState, LumiModel, LumiPlan, LumiSettings, LumiState } from "lumilio-desktop";
import { Application, isAvailable } from "nsh/desktop";

/** Whether this is the desktop app, which chooses its Server. */
export const desktop = isAvailable && platform.os !== "web";
/** Whether Windows's firewall guards this computer's Server. */
export const windowsFirewall = desktop && platform.os === "windows";

export type { LocalServerSettings, LocalServerState };

/** Set once the app is ending. */
let leaving = false;
/** How often this computer's Server started, and who waits for its next start. */
let starts = 0;
const awaiting = new Set<() => void>();
const nextStart = () => new Promise<void>((resolve) => awaiting.add(resolve));

/** Starts this computer's Server; resolves with its origin once it is ready. */
export async function startLocalServer(settings: LocalServerSettings): Promise<string> {
  const { LocalServer } = await import("lumilio-desktop");
  const ending = new Promise<never>(() => {});
  // It would outlive the stop of an app that ends.
  if (leaving) return ending;
  const port = await LocalServer.start(settings).catch((error: unknown) => {
    // The app's end cancels it: nobody asks any more.
    if (leaving) return ending;
    throw error;
  });
  starts++;
  for (const resolve of awaiting) resolve();
  awaiting.clear();
  // localhost, not 127.0.0.1: a browser on this computer signs in with a
  // passkey only on a name.
  return `http://localhost:${port}`;
}

/** Stops this computer's Server, if it runs, and waits until it has ended. */
export async function stopLocalServer(): Promise<void> {
  const { LocalServer } = await import("lumilio-desktop");
  if (!(await LocalServer.stop())) console.warn("lumilio-server did not end in time and was killed");
}

/** This computer's Server as it runs now; `null` when it does not. */
export async function localServerState(): Promise<LocalServerState | null> {
  const { LocalServer } = await import("lumilio-desktop");
  return (await LocalServer.state()) ?? null;
}

/** Has this computer's firewall let the local network reach its Server; `false` when the user declines what the system asks for that. */
export async function allowLan(): Promise<boolean> {
  const { LocalServer } = await import("lumilio-desktop");
  return LocalServer.allowLan();
}

/** What this computer's Server said last, once after it ended by itself; `null` while it runs. */
export async function localServerEnded(): Promise<string | null> {
  const { LocalServer } = await import("lumilio-desktop");
  return (await LocalServer.ended()) ?? null;
}

/** Shows the folder of this computer's Server's logs in the system's file manager. */
export async function revealServerLogs(): Promise<void> {
  const { LocalServer } = await import("lumilio-desktop");
  await LocalServer.revealLogs();
}

export type { FolderTask };

/** Between two looks that found nothing new. The Server holds such an answer for much longer itself. */
const LOOK_AGAIN_MS = 250;

/** Tells `heard` the tasks that wait for a folder on this computer, now, whenever they change and now and then, of each Server it runs. */
export async function watchFolderTasks(heard: (tasks: FolderTask[]) => void): Promise<void> {
  const { Folders } = await import("lumilio-desktop");
  let seen: number | undefined;
  for (;;) {
    const running = starts;
    const found = await Folders.waiting(seen);
    if (!found) {
      // Its Server has ended, and with it what was asked; maybe another runs by now.
      heard([]);
      seen = undefined;
      if (running === starts) await nextStart();
      continue;
    }
    // Also under a version seen before: a task that expired is gone from it.
    heard(found.tasks);
    if (found.version === seen) await new Promise((resolve) => setTimeout(resolve, LOOK_AGAIN_MS));
    seen = found.version;
  }
}

/** Asks for a folder in the system's dialog; `null` when the user chooses none. */
export async function chooseFolder(title: string, button: string): Promise<string | null> {
  const { Folders } = await import("lumilio-desktop");
  return (await Folders.choose(title, button)) ?? null;
}

/** Gives this computer's Server the folder picked for a task. The path goes no other way. */
export async function approveFolderTask(task: FolderTask, folder: string): Promise<void> {
  const { Folders } = await import("lumilio-desktop");
  await Folders.approve(task.id, task.nonce, folder);
}

/** Tells this computer's Server that nobody picks a folder for a task. */
export async function declineFolderTask(task: FolderTask): Promise<void> {
  const { Folders } = await import("lumilio-desktop");
  await Folders.decline(task.id);
}

// The requests this window made. Only these need no second question: what a
// task says of itself proves nothing.
const own = new Set<string>();
/** Notes that this window is about to make the request `id`. */
export const noteOwnRequest = (id: string) => void own.add(id);
/** Whether this window made the request `id`; once. */
export const takeOwnRequest = (id: string) => own.delete(id);

let finish: () => Promise<void> = async () => {};
/** Has `work` done before the app stops its Server, which still runs then. */
export function beforeLeaving(work: () => Promise<void>): void {
  finish = work;
}

/** Finishes what is under way, then stops this computer's Server. */
async function endServer() {
  await finish().catch((error: unknown) => console.warn(String(error)));
  // A Server that cannot be stopped ends with this process: its lifeline closes.
  await stopLocalServer().catch((error: unknown) => console.warn(String(error)));
}

/** Stops this computer's Server and starts it with `settings`; resolves with its origin once it is ready. */
export async function restartLocalServer(settings: LocalServerSettings): Promise<string> {
  await endServer();
  return startLocalServer(settings);
}

/** Ends the app with `end`, its Server first; only the first call counts. */
async function leave(end: () => void) {
  if (leaving) return;
  leaving = true;
  await endServer();
  end();
}
export const quitApp = () => leave(() => Application.quit());
/** Starts the app anew, as a browser reloads its page. */
export const restartApp = () => leave(() => Application.restart());

export type { LumiModel, LumiPlan, LumiSettings, LumiState };

/** Controls Lumi on this computer, which speaks `language`: what `ext/lumilio-desktop` documents. */
export async function lumiOnThisComputer(language: "en" | "zh") {
  const { Lumi } = await import("lumilio-desktop");
  const speaks = language === "zh" ? "zh-CN" : "en";
  return {
    state: () => Lumi.state(speaks),
    install: () => Lumi.install(speaks),
    plan: (settings: LumiSettings) => Lumi.plan(speaks, settings),
    apply: (settings: LumiSettings, start: boolean) => Lumi.apply(speaks, settings, start),
    start: () => Lumi.start(speaks),
    stop: () => Lumi.stop(speaks),
    update: () => Lumi.update(speaks),
    logs: () => Lumi.logs(speaks),
  };
}
