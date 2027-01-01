// Changes to this computer's own Server, one at a time. Each restarts it, and
// one it does not start with is taken back. They go on while the page that
// asked for one is left.
import { signal } from "nsh";
import { t } from "nsh/i18n";
import { allowLan, chooseFolder, localServerState, restartApp, restartLocalServer, type LocalServerSettings } from "../../platform/desktop";
import { keepLocalSettings, localSettings, text } from "./localSettings";
import { transferring } from "../../lib/transfers";
import { connection, trouble } from "./server";

/** This computer's Server as it is set, and as it runs: nothing of that while it does not. */
export interface LocalServer {
  settings: LocalServerSettings;
  /** The folder of its Default Storage Location. */
  storage: string | null;
  /** Where others in the local network reach it; `null` while it is not shared or this computer is in none. */
  shared: string | null;
}

/** As last read with {@link readLocalServer}; `null` before. */
export const localServer = signal<LocalServer | null>(null);

/** Whether a change is being made. */
export const changing = signal(false);
/** Whether a change would end what the app is sending to the Server or saving from it. */
const interrupts = () => transferring() && !!localServer()?.storage;
/** Whether a change can be made now. */
export const changeable = () => !changing() && !interrupts();
/** Whether the change waits for the system's firewall, and the Server runs as before. */
export const asksFirewall = signal(false);
/** Why the Server did not start with the last change; `null` when it did. */
export const refused = signal<string | null>(null);

/** Why the Server is not shared after all; without a detail when the user declined what the system asked. `null` when nothing stood in the way. */
export const notShared = signal<{ detail?: string } | null>(null);

export async function readLocalServer(): Promise<void> {
  const [settings, state] = await Promise.all([localSettings(), localServerState()]);
  const origin = connection()?.origin;
  const shared = settings.lan && state?.address && origin ? `http://${state.address}:${new URL(origin).port}` : null;
  localServer.set({ settings, storage: state?.storage ?? null, shared });
}

/**
 * Restarts this computer's Server with a change. `false` when it did not start
 * with that, for the reason in {@link refused}, and runs as before, when it
 * cannot be shared ({@link notShared}), or while none can be made
 * ({@link changeable}).
 */
export async function changeLocalServer(change: Partial<LocalServerSettings>): Promise<boolean> {
  if (!changeable()) return false;
  changing.set(true);
  refused.set(null);
  notShared.set(null);
  try {
    const before = await localSettings();
    if (change.lan && (!(await reachable()) || interrupts())) {
      // One that ended meanwhile is this change's to start again.
      if (!(await localServerState())) await use(before).catch((error: unknown) => trouble.set({ kind: "startFailed", detail: text(error) }));
      return false;
    }
    try {
      await use({ ...before, ...change });
      return true;
    } catch (error) {
      await use(before).catch((again: unknown) => trouble.set({ kind: "startFailed", detail: text(again) }));
      refused.set(text(error));
      return false;
    }
  } finally {
    await readLocalServer().catch(() => undefined);
    changing.set(false);
  }
}

async function reachable(): Promise<boolean> {
  asksFirewall.set(true);
  try {
    if (await allowLan()) return true;
    notShared.set({});
  } catch (error) {
    notShared.set({ detail: text(error) });
  } finally {
    asksFirewall.set(false);
  }
  return false;
}

async function use(settings: LocalServerSettings): Promise<void> {
  // Kept first: a start that the app does not live to see goes on with the next.
  await keepLocalSettings(settings);
  const origin = await restartLocalServer(settings);
  const kind = trouble()?.kind;
  if (kind === "stopped" || kind === "startFailed") trouble.set(null);
  // Something else took its port meanwhile, and the session belongs to the old one.
  if (origin !== connection()?.origin) await restartApp();
}

/** Asks for the folder of the Default Storage Location and uses it, as {@link changeLocalServer} does; `false` also when the user chose none. */
export async function chooseDefaultLocation(): Promise<boolean> {
  refused.set(null);
  const storage = await chooseFolder(t("desktop.settings.location.dialog"), t("desktop.settings.location.use"));
  if (storage === null) return false;
  return changeLocalServer({ storage });
}
