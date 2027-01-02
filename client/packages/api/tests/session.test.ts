import { expect, test } from "nsh/test";
import { createApiClient, createSession, inProcessLock, parseEvents, RefreshNotStarted, type ServerEvent } from "lumilio-api";

const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });
const origin = "https://lumilio.test";
type Input = Request | string | URL;
const pathOf = (input: Input) => new URL(input instanceof Request ? input.url : String(input)).pathname;
const auth = (input: Input) => (input instanceof Request ? input.headers.get("Authorization") : null);

async function* chunks(parts: string[]) {
  for (const part of parts) yield part;
}

test("event parser joins data lines and survives split CRLF", async () => {
  const events: ServerEvent[] = [];
  const input = [": hi\r", '\nid: 7\r\nevent: operations\r\ndata: {"a":\r', "\ndata: 1}\r\n\r\n", "retry: 250\ndata: x\n\n"];
  for await (const event of parseEvents(chunks(input))) events.push(event);
  expect(events).toEqual([
    { event: "operations", data: '{"a":\n1}', id: "7", retry: undefined },
    { event: "message", data: "x", id: "7", retry: 250 },
  ]);
});

test("five concurrent 401s cause one refresh and five replays", async () => {
  let refreshes = 0;
  const session = createSession({
    origin,
    lock: inProcessLock,
    fetch: async (input) => {
      const path = pathOf(input);
      if (path === "/api/v1/auth/csrf") return json(200, { csrfToken: "proof" });
      if (path === "/api/v1/auth/refresh") {
        refreshes++;
        await new Promise((resolve) => setTimeout(resolve, 20));
        return json(200, { token: "new", csrfToken: "proof2" });
      }
      return auth(input) === "Bearer new" ? json(200, {}) : json(401, {});
    },
  });
  const statuses = await Promise.all(Array.from({ length: 5 }, () => session.request("/api/v1/auth/me").then((r) => r.status)));
  expect(statuses).toEqual([200, 200, 200, 200, 200]);
  expect(refreshes).toBe(1);
});

test("an outage during refresh keeps the session; a refused refresh ends it", async () => {
  let refresh: () => Response = () => {
    throw new TypeError("connection refused");
  };
  let expired = 0;
  const session = createSession({
    origin,
    lock: inProcessLock,
    onExpired: () => expired++,
    fetch: async (input) => {
      const path = pathOf(input);
      if (path === "/api/v1/auth/csrf") return json(200, { csrfToken: "proof" });
      if (path === "/api/v1/auth/refresh") return refresh();
      return json(401, {});
    },
  });
  let failure: unknown;
  await session.request("/api/v1/auth/me").catch((error) => (failure = error));
  expect(String(failure)).toContain("connection refused");
  refresh = () => json(503, {});
  await session.request("/api/v1/auth/me").catch(() => {});
  expect(expired).toBe(0);
  refresh = () => json(401, {});
  expect((await session.request("/api/v1/auth/me")).status).toBe(401);
  expect(expired).toBe(1);
});

test("only a refresh that did not happen says so", async () => {
  const good = () => json(200, { csrfToken: "proof" });
  const fail = (error: Error) => () => {
    throw error;
  };
  const asked = async (proof: () => Response, refresh: () => Response = good) => {
    const session = createSession({ origin, lock: inProcessLock, fetch: async (input) => (pathOf(input) === "/api/v1/auth/csrf" ? proof() : refresh()) });
    return session.refresh().then(
      () => null,
      (error: unknown) => error instanceof RefreshNotStarted,
    );
  };
  expect(await asked(fail(new TypeError("connection refused")))).toBe(true);
  expect(await asked(() => json(502, {}))).toBe(true);
  expect(await asked(good, () => json(503, {}))).toBe(true);
  // The Server may have rotated the cookie.
  expect(await asked(good, () => json(502, {}))).toBe(false);
  expect(await asked(good, fail(new TypeError("connection reset")))).toBe(false);
  // What the system that keeps the sign-in said.
  expect(await asked(fail(new Error("not allowed")))).toBe(false);
});

test("a Server that is not ready is sent no refresh, and the session stays", async () => {
  const paths: string[] = [];
  let ready = false;
  let expired = 0;
  const session = createSession({
    origin,
    lock: inProcessLock,
    onExpired: () => expired++,
    ready: async () => {
      if (!ready) throw new TypeError("replaced");
    },
    fetch: async (input) => {
      const path = pathOf(input);
      paths.push(path);
      if (path === "/api/v1/auth/csrf") return json(200, { csrfToken: "proof" });
      if (path === "/api/v1/auth/refresh") return json(200, { token: "new", csrfToken: "proof2" });
      return auth(input) === "Bearer new" ? json(200, {}) : json(401, {});
    },
  });
  let failure: unknown;
  await session.request("/api/v1/albums").catch((error) => (failure = error));
  expect(String(failure)).toContain("replaced");
  expect(paths).toEqual(["/api/v1/albums"]);
  expect(expired).toBe(0);
  ready = true;
  expect((await session.request("/api/v1/albums")).status).toBe(200);
});

test("signing out forgets the sign-in even when the Server is away", async () => {
  let forgotten = 0;
  const session = createSession({
    origin,
    lock: inProcessLock,
    forget: async () => void forgotten++,
    fetch: async () => {
      throw new TypeError("connection refused");
    },
  });
  session.adopt({ token: "t", csrfToken: "c" });
  expect(await session.logout()).toEqual({ revoked: false, forgotten: true });
  expect(forgotten).toBe(1);
  expect(session.signedIn()).toBe(false);
});

test("a request refused while the user signs out is not an expired session", async () => {
  let forgotten = () => {};
  let signedOut = false;
  let expired = 0;
  const session = createSession({
    origin,
    lock: inProcessLock,
    onExpired: () => expired++,
    forget: () => new Promise((resolve) => (forgotten = resolve)),
    fetch: async (input) =>
      pathOf(input) === "/api/v1/auth/logout" ? new Response(null, { status: 204 }) : pathOf(input) === "/api/v1/auth/csrf" && !signedOut ? json(200, { csrfToken: "proof" }) : json(401, {}),
  });
  session.adopt({ token: "t", csrfToken: "c" });
  const logout = session.logout();
  // The Server has ended the session; the system still asks about the stored sign-in.
  await new Promise((resolve) => setTimeout(resolve, 5));
  signedOut = true;
  expect((await session.request("/api/v1/auth/me")).status).toBe(401);
  forgotten();
  await logout;
  expect(expired).toBe(0);
  // The next session's end is told again.
  session.adopt({ token: "t2", csrfToken: "c2" });
  await session.request("/api/v1/auth/me");
  expect(expired).toBe(1);
});

test("the in-process lock runs one holder at a time", async () => {
  const order: string[] = [];
  const hold = (name: string, ms: number) =>
    inProcessLock("x", async () => {
      order.push(name + ">");
      await new Promise((resolve) => setTimeout(resolve, ms));
      order.push("<" + name);
    });
  await Promise.all([hold("a", 20), hold("b", 1)]);
  expect(order).toEqual(["a>", "<a", "b>", "<b"]);
});

test("stream reconnects with Last-Event-ID and stops at done", async () => {
  const sent: (string | null)[] = [];
  const bodies = ["id: 1\ndata: a\n\n", "id: 2\nevent: done\ndata: b\n\n"];
  const session = createSession({
    origin,
    lock: inProcessLock,
    wait: async () => {},
    fetch: async (input) => {
      sent.push(input instanceof Request ? input.headers.get("Last-Event-ID") : null);
      return new Response(bodies.shift() ?? "", { status: 200 });
    },
  });
  const seen: string[] = [];
  await session.stream("/events", (event) => seen.push(event.data), new AbortController().signal);
  expect(seen).toEqual(["a", "b"]);
  expect(sent).toEqual([null, "1"]);
});

test("media token is reused until the renewal buffer", async () => {
  let clock = 0;
  let issued = 0;
  const session = createSession({
    origin,
    lock: inProcessLock,
    mediaBufferMs: 5000,
    now: () => clock,
    fetch: async () => json(200, { token: "m" + ++issued, expires_at: new Date(clock + 20000).toISOString() }),
  });
  expect(await session.mediaToken()).toBe("m1");
  clock = 14000;
  expect(await session.mediaToken()).toBe("m1");
  clock = 15001;
  expect(await session.mediaToken()).toBe("m2");
});

test("the typed client sends the Bearer token and CSRF proof through the session", async () => {
  const seen: { path: string; auth: string | null; csrf: string | null }[] = [];
  const session = createSession({
    origin,
    lock: inProcessLock,
    fetch: async (input) => {
      const request = input as Request;
      seen.push({ path: pathOf(request), auth: request.headers.get("Authorization"), csrf: request.headers.get("X-CSRF-Token") });
      return json(200, { user_id: 1, username: "probe" });
    },
  });
  session.adopt({ token: "t1", csrfToken: "c1" });
  const client = createApiClient(session);
  const { data } = await client.GET("/api/v1/auth/me");
  await client.POST("/api/v1/auth/logout", {});
  expect(data?.username).toBe("probe");
  expect(seen).toEqual([
    { path: "/api/v1/auth/me", auth: "Bearer t1", csrf: null },
    { path: "/api/v1/auth/logout", auth: "Bearer t1", csrf: "c1" },
  ]);
});
