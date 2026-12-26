// The app's one session and typed client, against one Server for the life of
// the process: the one that served the page on the web, the one the desktop
// app chose before its first screen. Another Server needs a restart, so no
// module ever holds state of two.
import { UrlScheme } from "nsh";
import { createApiClient, createQueryClient, createSession, type ApiClient, type Session, type SessionOptions } from "lumilio-api";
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

export const queries = createQueryClient();

/**
 * A load's own abort signal (a resource's `info.signal`), still bounded by
 * the session's timeout: the session times out only requests without a
 * signal of their own (S5), so a superseded load aborts and a wedged one
 * still ends.
 */
export const bounded = (signal: AbortSignal): AbortSignal => AbortSignal.any([signal, AbortSignal.timeout(REQUEST_TIMEOUT_MS)]);
