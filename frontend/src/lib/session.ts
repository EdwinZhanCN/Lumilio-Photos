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
export const session = createSession({ origin, lock, onExpired: () => expiredListeners.forEach((listener) => listener()) });
export const api = createApiClient(session);
export const queries = createQueryClient();
