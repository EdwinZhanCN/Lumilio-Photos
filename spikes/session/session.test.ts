import { expect, open, test } from "nsh/test";
import { createSession, parseEvents, type ServerEvent } from "./session";

const json = (status: number, body: unknown) =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });

async function* chunks(parts: string[]) {
  for (const part of parts) yield part;
}

test("event parser joins data lines and survives split CRLF", async () => {
  const events: ServerEvent[] = [];
  const input = [": hi\r", "\nid: 7\r\nevent: operations\r\ndata: {\"a\":\r", "\ndata: 1}\r\n\r\n", "retry: 250\ndata: x\n\n"];
  for await (const event of parseEvents(chunks(input))) events.push(event);
  expect(events).toEqual([
    { event: "operations", data: "{\"a\":\n1}", id: "7", retry: undefined },
    { event: "message", data: "x", id: "7", retry: 250 },
  ]);
});

test("five concurrent 401s cause one refresh and five replays", async () => {
  const calls: string[] = [];
  let fresh = false;
  const session = createSession({
    origin: "https://lumilio.test",
    lock: false,
    mediaBufferMs: 0,
    fetch: async (url, init) => {
      const path = new URL(String(url)).pathname;
      const auth = (init?.headers as Record<string, string> | undefined)?.Authorization;
      calls.push(path);
      if (path === "/api/v1/auth/csrf") return json(200, { csrfToken: "proof" });
      if (path === "/api/v1/auth/refresh") {
        await new Promise((resolve) => setTimeout(resolve, 20));
        fresh = true;
        return json(200, { token: "new", csrfToken: "proof2" });
      }
      return fresh && auth === "Bearer new" ? json(200, {}) : json(401, {});
    },
  });
  const statuses = await Promise.all(
    Array.from({ length: 5 }, () => session.request("/api/v1/auth/me").then((r) => r.status)),
  );
  expect(statuses).toEqual([200, 200, 200, 200, 200]);
  expect(calls.filter((path) => path === "/api/v1/auth/refresh").length).toBe(1);
  expect(session.counters.refreshes).toBe(1);
});

test("an outage during refresh keeps the session; a refused refresh ends it", async () => {
  let refresh: () => Response = () => {
    throw new TypeError("connection refused");
  };
  const session = createSession({
    origin: "https://lumilio.test",
    lock: false,
    mediaBufferMs: 0,
    fetch: async (url) => {
      const path = new URL(String(url)).pathname;
      if (path === "/api/v1/auth/csrf") return json(200, { csrfToken: "proof" });
      if (path === "/api/v1/auth/refresh") return refresh();
      return json(401, {});
    },
  });
  let failure: unknown;
  await session.request("/api/v1/auth/me").catch((error) => (failure = error));
  expect(String(failure)).toContain("connection refused");
  expect(session.counters.expired).toBe(0);
  refresh = () => json(503, {});
  await session.request("/api/v1/auth/me").catch(() => {});
  expect(session.counters.expired).toBe(0);
  refresh = () => json(401, {});
  expect((await session.request("/api/v1/auth/me")).status).toBe(401);
  expect(session.counters.expired).toBe(1);
});

test("stream reconnects with Last-Event-ID and stops at done", async () => {
  const sent: (string | undefined)[] = [];
  const bodies = ["id: 1\ndata: a\n\n", "id: 2\nevent: done\ndata: b\n\n"];
  const session = createSession({
    origin: "https://lumilio.test",
    lock: false,
    mediaBufferMs: 0,
    wait: async () => {},
    fetch: async (_url, init) => {
      sent.push((init?.headers as Record<string, string>)["Last-Event-ID"]);
      return new Response(bodies.shift() ?? "", { status: 200 });
    },
  });
  const seen: string[] = [];
  await session.stream("/events", (event) => seen.push(event.data), new AbortController().signal);
  expect(seen).toEqual(["a", "b"]);
  expect(sent).toEqual([undefined, "1"]);
  expect(session.counters.reconnects).toBe(1);
});

test("media token is reused until the renewal buffer", async () => {
  let clock = 0;
  let issued = 0;
  const session = createSession({
    origin: "https://lumilio.test",
    lock: false,
    mediaBufferMs: 5000,
    now: () => clock,
    fetch: async () => json(200, { token: "m" + ++issued, expires_at: new Date(clock + 20000).toISOString() }),
  });
  expect(await session.mediaToken()).toBe("m1");
  clock = 14000;
  expect(await session.mediaToken()).toBe("m1");
  clock = 15001;
  expect(await session.mediaToken()).toBe("m2");
  expect(session.counters.mediaTokens).toBe(2);
});

test("the app takes and releases the host lock around a refresh", async () => {
  const app = await open("./App.tsx", {
    host: { handlers: { "locks.acquire": "1", "locks.release": null } },
    network: {
      "GET http://localhost/api/v1/auth/csrf": { body: { csrfToken: "proof" } },
      "POST http://localhost/api/v1/auth/refresh": { body: { token: "t", csrfToken: "p" } },
    },
  });
  await app.press("Restore");
  await app.waitUntil(() => app.texts().some((text) => text.includes(" refreshes=1 ")));
  expect(app.host.calls().map((call) => call.name)).toEqual(["locks.acquire", "locks.release"]);
});
