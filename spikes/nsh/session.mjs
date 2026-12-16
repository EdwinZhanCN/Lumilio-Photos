// S5: the session spike against the frozen Server image, same origin, on
// loopback. Two tabs share the refresh cookie; access tokens live 8 s and
// media tokens 20 s so expiry happens during the run. Pass `--control` to
// repeat the bursts with the cross-tab lock disabled.
import assert from "node:assert/strict";
import { execFileSync, spawn } from "node:child_process";
import { createWriteStream } from "node:fs";
import { mkdtemp, rm, writeFile } from "node:fs/promises";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { chromium } from "playwright";

const image = process.env.LUMILIO_SERVER_IMAGE ?? "localhost/lumilio-photos-demo:44d47d07";
const bundle = resolve("../session/.nsh/out/Session");
const control = process.argv.includes("--control");
const user = "s5-admin";
const pass = "Lumilio-S5-2026!";
const jpeg = Buffer.from(
  "/9j/2wCEAAYEBQYFBAYGBQYHBwYIChAKCgkJChQODwwQFxQYGBcUFhYaHSUfGhsjHBYWICwgIyYnKSopGR8tMC0oMCUoKSgBBwcHCggKEwoKEygaFhooKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKP/AABEIACAAIAMBIgACEQEDEQH/xAGiAAABBQEBAQEBAQAAAAAAAAAAAQIDBAUGBwgJCgsQAAIBAwMCBAMFBQQEAAABfQECAwAEEQUSITFBBhNRYQcicRQygZGhCCNCscEVUtHwJDNicoIJChYXGBkaJSYnKCkqNDU2Nzg5OkNERUZHSElKU1RVVldYWVpjZGVmZ2hpanN0dXZ3eHl6g4SFhoeIiYqSk5SVlpeYmZqio6Slpqeoqaqys7S1tre4ubrCw8TFxsfIycrS09TV1tfY2drh4uPk5ebn6Onq8fLz9PX29/j5+gEAAwEBAQEBAQEBAQAAAAAAAAECAwQFBgcICQoLEQACAQIEBAMEBwUEBAABAncAAQIDEQQFITEGEkFRB2FxEyIygQgUQpGhscEJIzNS8BVictEKFiQ04SXxFxgZGiYnKCkqNTY3ODk6Q0RFRkdISUpTVFVWV1hZWmNkZWZnaGlqc3R1dnd4eXqCg4SFhoeIiYqSk5SVlpeYmZqio6Slpqeoqaqys7S1tre4ubrCw8TFxsfIycrS09TV1tfY2dri4+Tl5ufo6ery8/T19vf4+fr/2gAMAwEAAhEDEQA/APDrTTuny1s2mndOK2bTTunFbNpp3T5a+5r47zObKsy21Me007p8tbNpp3T5a2bTTuny1s2mndOK8evjvM/ScqzLbUxbTTunFbNpp3T5a2bTTuny1tWmndPlrx6+O8z+ecqzHbUxrTTuny1s2mndOK2bTTunFbVpp3TivGr47zP0nKsx21P/2Q==",
  "base64",
);

const port = await new Promise((done) => {
  const probe = createServer().listen(0, "127.0.0.1", () => {
    const { port } = probe.address();
    probe.close(() => done(port));
  });
});
const origin = `http://127.0.0.1:${port}`;
const name = `lumilio-s5-${process.pid}`;
const scratch = await mkdtemp(join(tmpdir(), "lumilio-s5-"));
const config = join(scratch, "session.toml");
const log = createWriteStream(join(scratch, "server.log"));
const base = execFileSync("podman", ["run", "--rm", "--entrypoint", "cat", image, "/app/config/docker-http.toml"]).toString();
await writeFile(
  config,
  base
    .replace(/^listen = .*$/m, `listen = "127.0.0.1:${port}"`)
    .replace(/^access_token_ttl = .*$/m, 'access_token_ttl = "8s"')
    .replace(/^media_token_ttl = .*$/m, 'media_token_ttl = "20s"'),
);
execFileSync("podman", ["volume", "create", name]);

let server;
async function start() {
  server = spawn("podman", [
    "run", "--rm", "--name", name, "--network", "host", "--security-opt", "label=disable",
    "-v", `${config}:/app/config/session.toml:ro`, "-v", `${bundle}:/app/web:ro`, "-v", `${name}:/data`,
    image, "server", "--config", "/app/config/session.toml",
  ], { stdio: ["ignore", "pipe", "pipe"] });
  server.stdout.pipe(log, { end: false });
  server.stderr.pipe(log, { end: false });
  const deadline = Date.now() + 120000;
  while (Date.now() < deadline) {
    try {
      if ((await fetch(origin + "/api/v1/health/ready")).ok) return;
    } catch {}
    await new Promise((r) => setTimeout(r, 500));
  }
  throw new Error("Server did not become ready; see " + join(scratch, "server.log"));
}
async function stop() {
  const exited = new Promise((r) => server.once("exit", r));
  execFileSync("podman", ["stop", "-t", "5", name]);
  await exited;
}

async function api(path, init = {}, token) {
  const headers = { ...(init.body && !(init.body instanceof FormData) ? { "content-type": "application/json" } : {}), ...init.headers };
  if (token) headers.authorization = "Bearer " + token;
  const response = await fetch(origin + path, { ...init, headers });
  const body = await response.json().catch(() => ({}));
  if (!response.ok) throw new Error(`${path}: ${response.status} ${JSON.stringify(body)}`);
  return body;
}

const browser = await chromium.launch();
try {
  const booted = Date.now();
  await start();
  console.log("Server ready (ms)", Date.now() - booted);
  const { token } = await api("/api/v1/auth/register/start", { method: "POST", body: JSON.stringify({ username: user, password: pass }) });
  const { repository } = await api("/api/v1/setup/primary-repository", {
    method: "POST", body: JSON.stringify({ name: "S5", storage_strategy: "flat" }),
  }, token);
  const form = new FormData();
  form.append("file", new Blob([jpeg], { type: "image/jpeg" }), "s5.jpg");
  form.append("repository_id", repository.id);
  await api("/api/v1/assets", { method: "POST", body: form }, token);
  let asset;
  for (let i = 0; i < 120 && !asset; i++) {
    const list = await api("/api/v1/assets/list", {
      method: "POST",
      body: JSON.stringify({ filter: { repository_id: repository.id }, pagination: { limit: 5, offset: 0 }, stack_mode: "expanded" }),
    }, token);
    asset = list.items?.[0]?.media_item?.primary_asset?.asset_id;
    if (!asset) await new Promise((r) => setTimeout(r, 500));
  }
  assert.ok(asset, "Seeded asset never appeared");

  const context = await browser.newContext();
  // Refresh POSTs across both tabs, to check that none overlap.
  const refreshes = [];
  context.on("request", (request) => {
    if (request.url().endsWith("/api/v1/auth/refresh")) refreshes.push({ request, start: Date.now() });
  });
  const finished = (request) => {
    const entry = refreshes.find((item) => item.request === request);
    if (entry) entry.end = Date.now();
  };
  context.on("requestfinished", finished);
  context.on("requestfailed", finished);
  const lock = control ? "0" : "1";
  const query = `asset=${asset}&buffer=5000&lock=${lock}`;
  async function tab(path) {
    const page = await context.newPage();
    page.on("pageerror", (error) => console.error("pageerror", error.message));
    page.on("console", (msg) => { if (msg.type() === "error") console.error("console", msg.text()); });
    await page.goto(origin + path);
    await page.getByRole("button", { name: "Restore" }).waitFor();
    return page;
  }
  const state = async (page) => {
    const text = await page.getByText(/^State /).filter({ visible: true }).first().textContent();
    return Object.fromEntries(text.slice(6).split(" ").map((pair) => pair.split("=")).map(([k, v]) => [k, v === "true" ? true : v === "false" ? false : Number(v)]));
  };
  const until = async (page, test, label, timeout = 20000) => {
    const deadline = Date.now() + timeout;
    for (;;) {
      const current = await state(page);
      if (test(current)) return current;
      if (Date.now() > deadline) throw new Error(`${label}: ${JSON.stringify(current)}`);
      await page.waitForTimeout(100);
    }
  };

  const a = await tab(`/?user=${user}&pass=${encodeURIComponent(pass)}&${query}`);
  await a.getByRole("button", { name: "Sign in" }).click();
  await until(a, (s) => s.signedIn && s.loads > 0, "Tab A sign-in");
  const b = await tab(`/?${query}`);
  await b.getByRole("button", { name: "Restore" }).click();
  await until(b, (s) => s.signedIn && s.loads > 0, "Tab B restore");
  const started = Date.now();

  const rounds = [];
  for (let round = 0; round < 3; round++) {
    await a.waitForTimeout(9000);
    const before = refreshes.length;
    await Promise.all([a, b].map((page) => page.getByRole("button", { name: "Burst" }).click()));
    const results = [];
    for (const page of [a, b]) {
      const text = page.getByText(/^Burst \d/).filter({ visible: true }).first();
      await text.waitFor({ timeout: 20000 });
      results.push(await text.textContent());
    }
    rounds.push({ refreshPosts: refreshes.length - before, results });
    await Promise.all([a, b].map((page) => page.getByText("Burst running").filter({ visible: true }).first().waitFor({ state: "hidden" }).catch(() => {})));
  }
  const states = { a: await state(a), b: await state(b) };
  const sorted = refreshes.filter((item) => item.end).sort((x, y) => x.start - y.start);
  const overlaps = sorted.filter((item, i) => i > 0 && item.start < sorted[i - 1].end).length;
  console.log({ control, rounds, refreshPosts: refreshes.length, overlaps, states });
  if (control) {
    console.log("Control run: failures expected without the lock",
      states.a.failedRefreshes + states.b.failedRefreshes, states.a.expired + states.b.expired);
    process.exitCode = 0;
  } else {
    for (const round of rounds) assert.deepEqual(round.results, ["Burst 200,200,200,200,200", "Burst 200,200,200,200,200"]);
    assert.equal(overlaps, 0, "Two refresh POSTs overlapped");
    for (const s of Object.values(states)) {
      assert.equal(s.failedRefreshes, 0);
      assert.equal(s.expired, 0);
      assert.equal(s.errors, 0);
      // Five concurrent 401s per burst, at most one refresh per burst plus
      // one per media-token renewal window.
      assert.ok(s.unauthorized >= 15);
    }

    // SSE: stream, restart the Server after the access token expired, and
    // check that the stream resumes with a refreshed token.
    await a.getByRole("button", { name: "Stream" }).click();
    await until(a, (s) => s.events >= 4, "Stream start");
    const stopAt = Date.now();
    await stop();
    const stopMs = Date.now() - stopAt;
    // Counts once the old process is gone: whatever arrives next came
    // through a new connection to the restarted Server.
    const down = await state(a);
    await a.waitForTimeout(9000);
    await start();
    const resumed = await until(a, (s) => s.events >= down.events + 4, "Stream resume", 60000);
    console.log({ stopMs, restartMs: Date.now() - stopAt, down, resumed });
    assert.ok(resumed.reconnects > down.reconnects);
    assert.ok(resumed.unauthorized > down.unauthorized, "Reconnect did not need a refreshed token");
    assert.equal(resumed.expired, 0);
    assert.equal(resumed.failedRefreshes, 0);
    await a.getByRole("button", { name: "Stop" }).click();

    // Media: tokens renew 5 s before their 20 s expiry, one URL per token.
    // Let a full renewal window pass after the restart before counting.
    await a.waitForTimeout(16000);
    const elapsed = Date.now() - started;
    const media = { a: await state(a), b: await state(b) };
    console.log({ elapsedMs: elapsed, media });
    for (const s of Object.values(media)) {
      assert.equal(s.errors, 0, "A media URL failed to load");
      assert.equal(s.expired, 0);
      assert.equal(s.urls, s.mediaTokens);
      assert.equal(s.loads, s.urls);
      // Expected renewals, less the windows that fell inside the outage.
      assert.ok(s.mediaTokens >= Math.floor((elapsed - (Date.now() - stopAt)) / 15000) + 1, "Media token was not renewed");
      assert.ok(s.mediaTokens <= Math.ceil(elapsed / 15000) + 2, "Media token churn");
    }
    console.log("S5 session probe passed");
  }
} catch (error) {
  process.exitCode = 1;
  throw error;
} finally {
  await browser.close();
  try { await stop(); } catch {}
  try { execFileSync("podman", ["volume", "rm", "-f", name]); } catch {}
  log.end();
  if (process.exitCode) console.log("Server log kept in", scratch);
  else await rm(scratch, { recursive: true });
}
