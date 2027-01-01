// The desktop app's own port: the server packaged with it, run as a child
// process by ext/lumilio-desktop. That crate is linked on the desktops only,
// so it loads behind `desktop`.
import { platform } from "nsh";
import type { FolderTask } from "lumilio-desktop";
import { Application, isAvailable } from "nsh/desktop";

/** Whether this is the desktop app, which chooses its Server. */
export const desktop = isAvailable && platform.os !== "web";

/** Starts this computer's Server; resolves with its origin once it is ready. */
export async function startLocalServer(): Promise<string> {
  const { LocalServer } = await import("lumilio-desktop");
  // localhost, not 127.0.0.1: a browser on this computer signs in with a
  // passkey only on a name.
  return `http://localhost:${await LocalServer.start()}`;
}

/** Stops this computer's Server, if it runs, and waits until it has ended. */
export async function stopLocalServer(): Promise<void> {
  const { LocalServer } = await import("lumilio-desktop");
  if (!(await LocalServer.stop())) console.warn("lumilio-server did not end in time and was killed");
}

export type { FolderTask };

/** Between two looks that found nothing new. The Server holds such an answer for much longer itself. */
const LOOK_AGAIN_MS = 250;

/** Tells `heard` the tasks that wait for a folder on this computer, now, whenever they change and now and then; resolves when its Server no longer runs. */
export async function watchFolderTasks(heard: (tasks: FolderTask[]) => void): Promise<void> {
  const { Folders } = await import("lumilio-desktop");
  let seen: number | undefined;
  for (;;) {
    const found = await Folders.waiting(seen);
    if (!found) return;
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
/** Has `work` done before the app quits or restarts, while its Server still runs. */
export function beforeLeaving(work: () => Promise<void>): void {
  finish = work;
}

/** Finishes what is under way and stops the Server, then ends the app with `end`; only the first call counts. */
let leaving = false;
async function leave(end: () => void) {
  if (leaving) return;
  leaving = true;
  await finish().catch((error: unknown) => console.warn(String(error)));
  // A Server that cannot be stopped ends with this process: its lifeline closes.
  await stopLocalServer().catch((error: unknown) => console.warn(String(error)));
  end();
}
export const quitApp = () => leave(() => Application.quit());
/** Starts the app anew, as a browser reloads its page. */
export const restartApp = () => leave(() => Application.restart());
