// The app's one session and typed client, against one Server for the life of
// the process: the one that served the page on the web, the one the desktop
// app chose before its first screen. Another Server needs a restart, so no
// module ever holds state of two.
import { UrlScheme } from "nsh";
import { createApiClient, createQueryClient, createSession, RefreshNotStarted, type ApiClient, type Session, type SessionOptions } from "lumilio-api";
import { lock } from "../platform/locks";

// Refresh exhaustion ends the session; the app root listens (web/'s
// notifySessionExpired, once per session).
const expiredListeners = new Set<() => void>();
export const onSessionExpired = (listener: () => void) => {
  expiredListeners.add(listener);
  return () => expiredListeners.delete(listener);
};
const REQUEST_TIMEOUT_MS = 15_000;
export let session: Session;
export let api: ApiClient;

/**
 * Points the session and the client at a Server. Only before the app mounts.
 * `native` is how a desktop app signs in, and what it checks before a refresh.
 */
export function connect(origin: string, native?: Pick<SessionOptions, "fetch" | "forget" | "ready">) {
  session = createSession({ ...native, origin, lock, timeoutMs: REQUEST_TIMEOUT_MS, onExpired: () => expiredListeners.forEach((listener) => listener()) });
  api = createApiClient(session);
}
connect(new URL(UrlScheme.url() ?? "http://localhost/").origin);

/** Before a start whose refresh did not happen asks for it again, while less than RESTORE_WITHIN_MS have passed. */
const RESTORE_AGAIN_MS = [250, 1000];
const RESTORE_WITHIN_MS = 10_000;

/**
 * Continues the cookie's session at the app's start: its token, or `null` when
 * the Server says there is none. A Server that is busy or away for a moment
 * says nothing about it, so it is asked again before the user has to sign in.
 */
export async function restoreSession(): Promise<string | null> {
  const until = Date.now() + RESTORE_WITHIN_MS;
  for (const pause of RESTORE_AGAIN_MS) {
    try {
      return await session.refresh();
    } catch (error) {
      if (!(error instanceof RefreshNotStarted) || Date.now() > until) throw error;
      await new Promise((resolve) => setTimeout(resolve, pause));
    }
  }
  return session.refresh();
}

export const queries = createQueryClient();

/**
 * A load's own abort signal (a resource's `info.signal`), still bounded by
 * the session's timeout: the session times out only requests without a
 * signal of their own (S5), so a superseded load aborts and a wedged one
 * still ends.
 */
export const bounded = (signal: AbortSignal): AbortSignal => AbortSignal.any([signal, AbortSignal.timeout(REQUEST_TIMEOUT_MS)]);
