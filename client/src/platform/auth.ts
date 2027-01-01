// Where the refresh cookie lives. On the web the browser has it. In a desktop
// app ext/lumilio-auth sends every request under /api/v1/auth/ and keeps the
// cookie with the system, so neither nsh's fetch nor this code ever sees it.
// That crate is linked on the desktops only, so it loads where it is used.
const PATH = "/api/v1/auth/";
const BODILESS = [204, 205, 304];

/** The system cannot read or keep the sign-in (a locked keychain, a refused prompt). */
export class CredentialError extends Error {}

export interface Auth {
  /** `fetch`, but for requests under /api/v1/auth/. */
  fetch: typeof fetch;
  /**
   * Reads the sign-in, before any request. The system may ask the user first,
   * so this waits as long as they take; rejects with a {@link CredentialError}.
   */
  unlock: () => Promise<void>;
  /** Drops the sign-in on this computer. */
  forget: () => Promise<void>;
}

/** Signs in natively to the Server at `origin`; the sign-in is kept under `account`. */
export async function openAuth(origin: string, account: string): Promise<Auth> {
  const { Auth } = await import("lumilio-auth");
  Auth.open(origin, account);
  return {
    async fetch(input, init) {
      const { pathname, search } = new URL(input instanceof Request ? input.url : input);
      if (!pathname.startsWith(PATH)) return fetch(input, init);
      const request = new Request(input, init);
      const body = ["GET", "HEAD"].includes(request.method) ? undefined : await request.text();
      // A request once sent runs to its end: it may replace the cookie.
      // Time the system takes, perhaps to ask the user, is not the Server's.
      const answer = await unlessAborted(request.signal, Auth.storing, () =>
        Auth.send(request.method, pathname + search, Object.fromEntries(request.headers), body).catch((error: unknown) => {
          throw new TypeError(`Network request failed: ${error instanceof Error ? error.message : String(error)}`);
        }),
      );
      if (answer.unkept != null) throw new CredentialError(answer.unkept);
      return new Response(BODILESS.includes(answer.status) ? null : answer.body, { status: answer.status, headers: answer.headers });
    },
    async unlock() {
      const refused = await Auth.unlock();
      if (refused != null) throw new CredentialError(refused);
    },
    forget: () => Auth.forget(),
  };
}

/** Settles as `start` does, or when `signal` aborts; one that times out while `excused` does not count. */
export function unlessAborted<T>(signal: AbortSignal, excused: () => boolean, start: () => Promise<T>): Promise<T> {
  return new Promise((resolve, reject) => {
    const abort = () => {
      if (signal.reason?.name !== "TimeoutError" || !excused()) reject(signal.reason);
    };
    if (signal.aborted) return abort();
    signal.addEventListener("abort", abort, { once: true });
    start()
      .then(resolve, reject)
      .finally(() => signal.removeEventListener("abort", abort));
  });
}
