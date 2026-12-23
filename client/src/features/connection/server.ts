// Which Server the desktop app uses: this computer's own (the default), or
// one the user gave an address. Kept on the device, read once per start.
import { signal } from "nsh";
import { connect } from "../../lib/session";
import { startLocalServer } from "../../platform/desktop";
import { readPreference, writePreference } from "../../platform/storage";

const PREFERENCE = "server";
const CHECK_TIMEOUT_MS = 10_000;

export interface Connection {
  origin: string;
  /** This computer's own Server, run by the app. */
  local: boolean;
}

/** The Server the app uses since this start; `null` until it is decided. */
export const connection = signal<Connection | null>(null);

/** Decides the Server, starting this computer's own if it is that one. */
export async function openConnection(): Promise<void> {
  const remote = await readPreference<string | null>(PREFERENCE, null);
  const origin = remote ?? (await startLocalServer());
  connect(origin);
  connection.set({ origin, local: remote === null });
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

/** Whether a Lumilio Server answers at an origin. */
export async function isServer(origin: string): Promise<boolean> {
  try {
    const response = await fetch(`${origin}/api/v1/setup/status`, { credentials: "omit", signal: AbortSignal.timeout(CHECK_TIMEOUT_MS) });
    return response.ok && typeof (await response.json()).admin_initialized === "boolean";
  } catch {
    return false;
  }
}
