// Which Server the desktop app uses: this computer's own (the default), or
// one the user gave an address. Kept on the device, read once per start.
import { signal } from "nsh";
import { connect } from "../../lib/session";
import { openAuth } from "../../platform/auth";
import { startLocalServer } from "../../platform/desktop";
import { readPreference, writePreference } from "../../platform/storage";
import { identify, type Mismatch } from "./identity";

const PREFERENCE = "server";
/** What this computer's own Server is called in the keychain: its port can change. */
const LOCAL_ACCOUNT = "This computer";

export interface Connection {
  origin: string;
  /** This computer's own Server, run by the app. */
  local: boolean;
  /** The Server's contract is older: what came later is missing. */
  older: boolean;
}

/** Why the app cannot use its Server now. */
export type Trouble = Mismatch | { kind: "startFailed"; detail: string };

/** The Server the app uses since this start; `null` until it is decided. */
export const connection = signal<Connection | null>(null);
/** The address the user chose; `null` is this computer's own Server. */
export const chosen = signal<string | null>(null);
/** At the start, or when the Server changed under the app; `null` when all is well. */
export const trouble = signal<Trouble | null>(null);

/**
 * Decides the Server, starting this computer's own if it is that one, or
 * checks the one decided again. What is wrong is in {@link trouble}.
 */
export async function openConnection(): Promise<void> {
  const current = connection();
  if (current) {
    const found = await identify(current.origin);
    return trouble.set("kind" in found ? found : null);
  }
  trouble.set(null);
  const remote = await readPreference<string | null>(PREFERENCE, null);
  chosen.set(remote);
  try {
    const found = await identify(remote ?? (await startLocalServer()));
    if ("kind" in found) return trouble.set(found);
    const { origin, older } = found;
    connect(origin, { ...(await openAuth(origin, remote === null ? LOCAL_ACCOUNT : origin)), ready: () => ready(origin) });
    connection.set({ origin, local: remote === null, older });
  } catch (error) {
    trouble.set({ kind: "startFailed", detail: error instanceof Error ? error.message : String(error) });
  }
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
