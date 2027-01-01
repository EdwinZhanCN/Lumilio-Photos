// Which Server the desktop app uses: this computer's own (the default), or
// one the user gave an address. Kept on the device, read once per start.
import { signal } from "nsh";
import { t } from "nsh/i18n";
import { connect } from "../../lib/session";
import { CredentialError, openAuth } from "../../platform/auth";
import { chooseFolder, restartApp, startLocalServer } from "../../platform/desktop";
import { readPreference, writePreference } from "../../platform/storage";
import { identify, type Mismatch } from "./identity";
import { keepLocalSettings, localSettings, text } from "./localSettings";

const PREFERENCE = "server";
/** What this computer's own Server is called where the system keeps sign-ins: its port can change. */
const LOCAL_ACCOUNT = "This computer";
/** The system reads a sign-in at once unless it asks the user. */
const ASKING_AFTER_MS = 500;

export interface Connection {
  origin: string;
  /** This computer's own Server, run by the app. */
  local: boolean;
  /** The Server's contract is older: what came later is missing. */
  older: boolean;
}

/** Why the app cannot use its Server now; `stopped`: this computer's own ended by itself; `signInLocked`: the system did not let it read the sign-in. */
export type Trouble = Mismatch | { kind: "startFailed" | "stopped"; detail: string } | { kind: "signInLocked" };

/** The Server the app uses since this start; `null` until it is decided. */
export const connection = signal<Connection | null>(null);
/** The address the user chose; `null` is this computer's own Server. */
export const chosen = signal<string | null>(null);
/** At the start, or when the Server changed under the app; `null` when all is well. */
export const trouble = signal<Trouble | null>(null);
/** Whether the user is giving the app another Server. */
export const choosing = signal(false);
/** At the start: the system seems to be asking the user for the sign-in. */
export const asking = signal(false);

/**
 * Decides the Server, starting this computer's own if it is that one, or
 * checks the one decided again. What is wrong is in {@link trouble}.
 */
export async function openConnection(): Promise<void> {
  const current = connection();
  if (current) {
    if (current.local) {
      try {
        // The session belongs to the port the Server had.
        if ((await startLocalServer(await localSettings())) !== current.origin) return void (await restartApp());
      } catch (error) {
        return trouble.set({ kind: "startFailed", detail: text(error) });
      }
    }
    const found = await identify(current.origin);
    return trouble.set("kind" in found ? found : null);
  }
  trouble.set(null);
  const remote = await readPreference<string | null>(PREFERENCE, null);
  chosen.set(remote);
  try {
    const found = await identify(remote ?? (await startLocalServer(await localSettings())));
    if ("kind" in found) return trouble.set(found);
    const { origin, older } = found;
    const auth = await openAuth(origin, remote === null ? LOCAL_ACCOUNT : origin);
    const slow = setTimeout(() => asking.set(true), ASKING_AFTER_MS);
    await auth.unlock().finally(() => {
      clearTimeout(slow);
      asking.set(false);
    });
    connect(origin, { fetch: auth.fetch, forget: auth.forget, ready: () => ready(origin) });
    connection.set({ origin, local: remote === null, older });
  } catch (error) {
    if (error instanceof CredentialError) return trouble.set({ kind: "signInLocked" });
    trouble.set({ kind: "startFailed", detail: text(error) });
  }
}

/** Asks for another folder for the Default Storage Location of a Server that does not start, and starts it with that; one it does not start with either is not kept. */
export async function startElsewhere(): Promise<void> {
  const storage = await chooseFolder(t("desktop.settings.location.dialog"), t("desktop.settings.location.use"));
  if (storage === null) return;
  const before = await localSettings();
  await keepLocalSettings({ ...before, storage });
  await openConnection();
  if (trouble()?.kind === "startFailed") await keepLocalSettings(before);
}

/** Before each refresh: the Server may have been replaced while the app ran. */
async function ready(origin: string): Promise<void> {
  const found = await identify(origin);
  if (!("kind" in found)) return;
  // One that is away may come back as it was; the app says so itself.
  if (found.kind !== "unreachable") trouble.set(found);
  throw new TypeError(`The Server at ${origin} cannot be used: ${found.kind}`);
}

/** Keeps the choice for the next start; `null` is this computer's own Server. */
export const chooseServer = (origin: string | null): Promise<void> => writePreference(PREFERENCE, origin);

/** The origin of a typed address, plain HTTP unless it says otherwise; `null` when it is none. */
export function originOf(address: string): string | null {
  const text = address.trim();
  try {
    const url = new URL(/^[a-z][a-z0-9+.-]*:\/\//i.test(text) ? text : `http://${text}`);
    return (url.protocol === "http:" || url.protocol === "https:") && url.hostname ? url.origin : null;
  } catch {
    return null;
  }
}
