// Engine-neutral session client for S5: Bearer token in memory, HttpOnly
// refresh cookie, CSRF on refresh, one refresh at a time across tabs, SSE over
// fetch, and media-token reuse (P2). No DOM or browser globals.
import { host } from "nsh";

export interface Counters {
  requests: number;
  unauthorized: number;
  refreshes: number;
  failedRefreshes: number;
  expired: number;
  events: number;
  reconnects: number;
  mediaTokens: number;
}

export interface SessionOptions {
  origin: string;
  /** Serialize refreshes across tabs through the host's Web Locks. */
  lock: boolean;
  /** Renew the media token this long before it expires. */
  mediaBufferMs: number;
  /** Bound every request without its own signal, so a single-flight promise cannot wedge. */
  timeoutMs?: number;
  fetch?: typeof fetch;
  now?: () => number;
  wait?: (ms: number, signal?: AbortSignal) => Promise<void>;
}

export interface ServerEvent {
  event: string;
  data: string;
  id?: string;
  retry?: number;
}

const LOCK = "lumilio-auth-refresh";
const unsafe = (method?: string) => !["GET", "HEAD", "OPTIONS"].includes((method ?? "GET").toUpperCase());

function sleep(ms: number, signal?: AbortSignal): Promise<void> {
  return new Promise((resolve) => {
    const timer = setTimeout(resolve, ms);
    signal?.addEventListener("abort", () => {
      clearTimeout(timer);
      resolve();
    }, { once: true });
  });
}

/** Splits a text stream into server-sent events (WHATWG event-stream rules). */
export async function* parseEvents(chunks: AsyncIterable<string>): AsyncGenerator<ServerEvent> {
  let buffer = "";
  let data: string[] = [];
  let event = "";
  let id: string | undefined;
  let retry: number | undefined;
  for await (const chunk of chunks) {
    buffer += chunk;
    for (;;) {
      const match = /\r\n|\r|\n/.exec(buffer);
      // A lone \r at the end may be the first half of \r\n.
      if (!match || (match[0] === "\r" && match.index === buffer.length - 1)) break;
      const line = buffer.slice(0, match.index);
      buffer = buffer.slice(match.index + match[0].length);
      if (line === "") {
        if (data.length) yield { event: event || "message", data: data.join("\n"), id, retry };
        data = [];
        event = "";
        retry = undefined;
        continue;
      }
      if (line.startsWith(":")) continue;
      const colon = line.indexOf(":");
      const field = colon < 0 ? line : line.slice(0, colon);
      let value = colon < 0 ? "" : line.slice(colon + 1);
      if (value.startsWith(" ")) value = value.slice(1);
      if (field === "data") data.push(value);
      else if (field === "event") event = value;
      else if (field === "id" && !value.includes("\0")) id = value;
      else if (field === "retry" && /^\d+$/.test(value)) retry = Number(value);
    }
  }
}

async function* decode(body: ReadableStream<Uint8Array>): AsyncGenerator<string> {
  const reader = body.getReader();
  const decoder = new TextDecoder();
  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      yield decoder.decode(value, { stream: true });
    }
    const tail = decoder.decode();
    if (tail) yield tail;
  } finally {
    reader.releaseLock();
  }
}

export function createSession(options: SessionOptions) {
  const send = options.fetch ?? ((input: string, init?: RequestInit) => fetch(input, init));
  const now = options.now ?? (() => Date.now());
  const wait = options.wait ?? sleep;
  const timeout = () => AbortSignal.timeout(options.timeoutMs ?? 15000);
  const counters: Counters = {
    requests: 0, unauthorized: 0, refreshes: 0, failedRefreshes: 0,
    expired: 0, events: 0, reconnects: 0, mediaTokens: 0,
  };
  let token: string | null = null;
  let csrf: string | null = null;
  let inflight: Promise<string | null> | null = null;
  let generation = 0;
  let media: { token: string; expiresAt: number } | null = null;
  let mediaInflight: Promise<string | null> | null = null;

  async function withLock<T>(operation: () => Promise<T>): Promise<T> {
    if (!options.lock) return operation();
    const id = await host.call<string>("locks.acquire", LOCK, { timeout: 0 });
    try {
      return await operation();
    } finally {
      await host.call("locks.release", id);
    }
  }

  function expire() {
    generation++;
    token = null;
    csrf = null;
    media = null;
    counters.expired++;
  }

  /** One refresh per tab at a time; across tabs, one at a time under the lock. */
  function refresh(): Promise<string | null> {
    if (inflight) return inflight;
    const started = generation;
    const pending = withLock(async () => {
      // The cookie may have rotated in another tab: ask for the proof bound to it.
      const proof = await send(options.origin + "/api/v1/auth/csrf", { credentials: "include", signal: timeout() });
      // Only an auth answer ends the session; outages and 5xx stay retryable.
      if (proof.status === 401 || proof.status === 403) return null;
      if (!proof.ok) throw new Error("CSRF proof failed: " + proof.status);
      const { csrfToken } = await proof.json();
      counters.refreshes++;
      const response = await send(options.origin + "/api/v1/auth/refresh", {
        method: "POST",
        credentials: "include",
        headers: { "X-CSRF-Token": csrfToken },
        signal: timeout(),
      });
      if (response.status === 401 || response.status === 403) {
        counters.failedRefreshes++;
        return null;
      }
      if (!response.ok) throw new Error("Refresh failed: " + response.status);
      const body = await response.json();
      if (started !== generation) return null;
      token = body.token;
      csrf = body.csrfToken;
      return token;
    }).finally(() => {
      if (inflight === pending) inflight = null;
    });
    inflight = pending;
    return pending;
  }

  function attach(init: RequestInit, bearer: string | null): RequestInit {
    const headers: Record<string, string> = { ...(init.headers as Record<string, string> | undefined) };
    if (bearer) headers.Authorization = "Bearer " + bearer;
    if (csrf && unsafe(init.method)) headers["X-CSRF-Token"] = csrf;
    return { ...init, headers, credentials: "include", signal: init.signal ?? timeout() };
  }

  /** Authenticated fetch: one replay after a refresh, as web/ does. */
  async function request(path: string, init: RequestInit = {}): Promise<Response> {
    counters.requests++;
    const used = token;
    const response = await send(options.origin + path, attach(init, used));
    if (response.status !== 401) return response;
    counters.unauthorized++;
    const next = token && token !== used ? token : await refresh();
    if (!next) {
      expire();
      return response;
    }
    return send(options.origin + path, attach(init, next));
  }

  async function signIn(username: string, password: string): Promise<boolean> {
    const response = await send(options.origin + "/api/v1/auth/login", {
      method: "POST",
      credentials: "include",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ username, password }),
      signal: timeout(),
    });
    if (!response.ok) return false;
    const body = await response.json();
    token = body.token;
    csrf = body.csrfToken;
    return Boolean(token);
  }

  /** Reuse one media token until `mediaBufferMs` before it expires. */
  function mediaToken(): Promise<string | null> {
    if (media && media.expiresAt - now() > options.mediaBufferMs) return Promise.resolve(media.token);
    if (mediaInflight) return mediaInflight;
    const pending = (async () => {
      const keep = () => (media && media.expiresAt > now() ? media.token : null);
      const response = await request("/api/v1/auth/media-token").catch(() => null);
      if (!response?.ok) return keep();
      const body = await response.json();
      counters.mediaTokens++;
      media = { token: body.token, expiresAt: Date.parse(body.expires_at) };
      return media.token;
    })().finally(() => {
      if (mediaInflight === pending) mediaInflight = null;
    });
    mediaInflight = pending;
    return pending;
  }

  /**
   * Server-sent events over fetch. Reconnects after the stream ends or fails,
   * honouring `retry:` and sending Last-Event-ID, until `signal` aborts or a
   * `done` event arrives.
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
          for await (const event of parseEvents(decode(response.body))) {
            counters.events++;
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
      counters.reconnects++;
      failures++;
      await wait(Math.min(delay * 2 ** Math.min(failures - 1, 4), 15000), signal);
    }
  }

  return {
    counters,
    request,
    refresh,
    signIn,
    mediaToken,
    stream,
    signedIn: () => token !== null,
  };
}

export type Session = ReturnType<typeof createSession>;
