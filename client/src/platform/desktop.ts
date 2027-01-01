// The desktop app's own port: the server packaged with it, run as a child
// process by ext/lumilio-desktop. That crate is linked on the desktops only,
// so it loads behind `desktop`.
import { platform } from "nsh";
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
