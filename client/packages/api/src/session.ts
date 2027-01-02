// The browser session (contract 8): Bearer access token in memory, HttpOnly
// refresh cookie, CSRF proof on refresh, and one refresh at a time across tabs.
// Engine-neutral: no DOM or browser globals; the cross-tab lock is a port.
import { decodeText, parseEvents, type ServerEvent } from "./sse";

/** Serializes refreshes across tabs (Web Locks on the web, in-process natively). */
export type Lock = <T>(name: string, operation: () => Promise<T>) => Promise<T>;

export const inProcessLock: Lock = (() => {
  const tails = new Map<string, Promise<unknown>>();
  return <T>(name: string, operation: () => Promise<T>) => {
    const run = (tails.get(name) ?? Promise.resolve()).then(operation, operation);
    tails.set(
      name,
      run.catch(() => undefined),
    );
    return run;
  };
})();

export interface SessionOptions {
  /** The Server origin, as the user chose it (D9). */
  origin: string;
  lock: Lock;
  /** Renew the media token this long before it expires (P2). */
  mediaBufferMs?: number;
  /** Bounds every request without its own signal, so no single flight can wedge (S5). */
  timeoutMs?: number;
  fetch?: typeof fetch;
  now?: () => number;
  wait?: (ms: number, signal?: AbortSignal) => Promise<void>;
  /** Runs before each refresh; when it rejects, nothing is sent and the session stays. */
  ready?: () => Promise<void>;
  /** Drops the refresh cookie where this app keeps it itself, not a browser. */
  forget?: () => Promise<void>;
  /** Called once when the session ends (a refused refresh). */
  onExpired?: () => void;
}

/** Nothing was refreshed and the cookie is as good as before, so a refresh can be asked for again. */
export class RefreshNotStarted extends Error {}

const REFRESH_LOCK = "lumilio-auth-refresh";
const NO_REFRESH = ["/auth/refresh", "/auth/csrf", "/auth/login", "/auth/register", "/auth/passkeys/login", "/auth/mfa/verify"];
const unsafe = (method?: string) => !["GET", "HEAD", "OPTIONS"].includes((method ?? "GET").toUpperCase());

function sleep(ms: number, signal?: AbortSignal): Promise<void> {
  return new Promise((resolve) => {
    const timer = setTimeout(resolve, ms);
    signal?.addEventListener(
      "abort",
      () => {
        clearTimeout(timer);
        resolve();
      },
      { once: true },
    );
  });
}

export function createSession(options: SessionOptions) {
  const send = options.fetch ?? ((input: Request | string, init?: RequestInit) => fetch(input, init));
  const now = options.now ?? (() => Date.now());
  const wait = options.wait ?? sleep;
  const timeout = () => AbortSignal.timeout(options.timeoutMs ?? 15000);
  const mediaBufferMs = options.mediaBufferMs ?? 60000;
  let token: string | null = null;
  let csrf: string | null = null;
  let inflight: Promise<string | null> | null = null;
  let generation = 0;
  let leaving = false;
  let media: { token: string; expiresAt: number } | null = null;
  let mediaInflight: Promise<string | null> | null = null;

  function expire() {
    generation++;
    token = null;
    csrf = null;
    media = null;
    // What is refused while the user signs out is their own doing.
    if (!leaving) options.onExpired?.();
  }

  /** One refresh per tab at a time; across tabs, one at a time under the lock. */
  function refresh(): Promise<string | null> {
    if (inflight) return inflight;
    const started = generation;
    const pending = options
      .lock(REFRESH_LOCK, async () => {
        await options.ready?.();
        // The cookie may have rotated in another tab: fetch the proof bound to it
        // inside the lock, or the refresh reads as token reuse (S5).
        const proof = await send(options.origin + "/api/v1/auth/csrf", { credentials: "include", signal: timeout() }).catch((error: unknown) => {
          // A TypeError is a request that got no answer; `fetch` of this session may have reasons of its own.
          throw error instanceof TypeError ? new RefreshNotStarted("CSRF proof failed", { cause: error }) : error;
        });
        // Only an auth answer ends the session; outages and 5xx stay retryable.
        if (proof.status === 401 || proof.status === 403) return null;
        if (!proof.ok) throw new RefreshNotStarted("CSRF proof failed: " + proof.status);
        const { csrfToken } = await proof.json();
        const response = await send(options.origin + "/api/v1/auth/refresh", {
          method: "POST",
          credentials: "include",
          headers: { "X-CSRF-Token": csrfToken },
          signal: timeout(),
        });
        if (response.status === 401 || response.status === 403) return null;
        // The Server's word that it did not rotate the cookie. After any other failure it
        // may have, and presenting the old one again signs the user out everywhere.
        if (response.status === 503) throw new RefreshNotStarted("Refresh failed: 503");
        if (!response.ok) throw new Error("Refresh failed: " + response.status);
        const body = await response.json();
        if (started !== generation) return null;
        token = body.token;
        csrf = body.csrfToken;
        return token;
      })
      .finally(() => {
        if (inflight === pending) inflight = null;
      });
    inflight = pending;
    return pending;
  }

  function authorize(request: Request, bearer: string | null): Request {
    const headers = new Headers(request.headers);
    if (bearer) headers.set("Authorization", "Bearer " + bearer);
    if (csrf && unsafe(request.method)) headers.set("X-CSRF-Token", csrf);
    return new Request(request, { headers, credentials: "include" });
  }

  /** Authenticated fetch of a Request: one replay after a refresh, as web/ does. */
  async function fetchRequest(input: Request): Promise<Response> {
    const request = input.signal ? input : new Request(input, { signal: timeout() });
    const replay = request.clone();
    const used = token;
    const response = await send(authorize(request, used));
    if (response.status !== 401 || NO_REFRESH.some((path) => new URL(request.url).pathname.endsWith(path))) return response;
    const next = token && token !== used ? token : await refresh();
    if (!next) {
      expire();
      return response;
    }
    return send(authorize(replay, next));
  }

  /** Authenticated fetch of a Server path. */
  function request(path: string, init: RequestInit = {}): Promise<Response> {
    return fetchRequest(new Request(options.origin + path, init));
  }

  /** Stores the session a sign-in, MFA or registration response issued. */
  function adopt(body: { token?: string; csrfToken?: string }) {
    if (!body.token) return false;
    generation++;
    token = body.token;
    csrf = body.csrfToken ?? null;
    return true;
  }

  /** Reuses one media token until `mediaBufferMs` before it expires (P2). */
  function mediaToken(): Promise<string | null> {
    if (media && media.expiresAt - now() > mediaBufferMs) return Promise.resolve(media.token);
    if (mediaInflight) return mediaInflight;
    const pending = (async () => {
      const keep = () => (media && media.expiresAt > now() ? media.token : null);
      const response = await request("/api/v1/auth/media-token").catch(() => null);
      if (!response?.ok) return keep();
      const body = await response.json();
      media = { token: body.token, expiresAt: Date.parse(body.expires_at) };
      return media.token;
    })().finally(() => {
      if (mediaInflight === pending) mediaInflight = null;
    });
    mediaInflight = pending;
    return pending;
  }

  /**
   * Server-sent events over fetch: reconnects after the stream ends or fails,
   * honouring `retry:` and sending Last-Event-ID, until `signal` aborts, a
   * `done` event arrives, or the session ends.
   */
  async function stream(path: string, onEvent: (event: ServerEvent) => void, signal: AbortSignal) {
    let lastId: string | undefined;
    let delay = 1000;
    let failures = 0;
    while (!signal.aborted) {
      let finished = false;
      try {
        const headers: Record<string, string> = { Accept: "text/event-stream" };
        if (lastId) headers["Last-Event-ID"] = lastId;
        const response = await request(path, { headers, signal });
        if (response.ok && response.body) {
          failures = 0;
          for await (const event of parseEvents(decodeText(response.body))) {
            if (event.id !== undefined) lastId = event.id;
            if (event.retry !== undefined) delay = event.retry;
            onEvent(event);
            if (event.event === "done") finished = true;
          }
        } else if (response.status === 401) {
          return;
        }
      } catch {
        if (signal.aborted) return;
      }
      if (finished || signal.aborted) return;
      failures++;
      await wait(Math.min(delay * 2 ** Math.min(failures - 1, 4), 15000), signal);
    }
  }

  /**
   * Revokes the cookie session under the same cross-tab lock as a refresh
   * (web/'s logoutBrowserSession), then forgets it here whatever the answer.
   * Resolves with whether the Server and this computer did.
   */
  async function logout(): Promise<{ revoked: boolean; forgotten: boolean }> {
    leaving = true;
    const revoked = await options
      .lock(REFRESH_LOCK, async () => {
        if (inflight) await inflight.catch(() => null);
        const proof = await send(options.origin + "/api/v1/auth/csrf", { credentials: "include", signal: timeout() });
        if (!proof.ok) return false;
        const { csrfToken } = await proof.json();
        const headers: Record<string, string> = { "X-CSRF-Token": csrfToken };
        if (token) headers.Authorization = "Bearer " + token;
        const response = await send(options.origin + "/api/v1/auth/logout", { method: "POST", credentials: "include", headers, signal: timeout() });
        return response.ok;
      })
      .catch(() => false);
    const forgotten = await (options.forget?.() ?? Promise.resolve()).then(
      () => true,
      () => false,
    );
    generation++;
    token = null;
    csrf = null;
    media = null;
    leaving = false;
    return { revoked, forgotten };
  }

  /** Headers for requests the session does not send itself (the host's uploads). */
  function authHeaders(): Record<string, string> {
    const headers: Record<string, string> = {};
    if (token) headers.Authorization = "Bearer " + token;
    if (csrf) headers["X-CSRF-Token"] = csrf;
    return headers;
  }

  return {
    origin: options.origin,
    authHeaders,
    fetch: fetchRequest,
    request,
    refresh,
    adopt,
    expire,
    logout,
    mediaToken,
    stream,
    signedIn: () => token !== null,
  };
}

export type Session = ReturnType<typeof createSession>;
