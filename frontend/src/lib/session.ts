// The app's one session and typed client, against the Server the app was
// served from (a native build will take the user's chosen origin, D9).
import { UrlScheme } from "nsh";
import { createApiClient, createQueryClient, createSession } from "lumilio-api";
import { lock } from "../platform/locks";

export const origin = new URL(UrlScheme.url() ?? "http://localhost/").origin;
// Refresh exhaustion ends the session; the app root listens (web/'s
// notifySessionExpired, once per session).
const expiredListeners = new Set<() => void>();
export const onSessionExpired = (listener: () => void) => {
  expiredListeners.add(listener);
  return () => expiredListeners.delete(listener);
};
const REQUEST_TIMEOUT_MS = 15_000;
export const session = createSession({ origin, lock, timeoutMs: REQUEST_TIMEOUT_MS, onExpired: () => expiredListeners.forEach((listener) => listener()) });
export const api = createApiClient(session);
export const queries = createQueryClient();

/**
 * A load's own abort signal (a resource's `info.signal`), still bounded by
 * the session's timeout: the session times out only requests without a
 * signal of their own (S5), so a superseded load aborts and a wedged one
 * still ends.
 */
export const bounded = (signal: AbortSignal): AbortSignal => AbortSignal.any([signal, AbortSignal.timeout(REQUEST_TIMEOUT_MS)]);
