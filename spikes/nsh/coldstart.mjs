// S14: cold start of the frozen web/ build (the image's /app/web) against the
// nsh shell, both behind the same frozen Server and RegisterSPA handler.
// Each sample is a fresh browser context: empty cache, no cookies.
import { createServer } from "node:http";
import { gzipSync } from "node:zlib";
import { chromium } from "playwright";
import { launch } from "./server.mjs";

// What `encode gzip` in a reverse proxy (or backlog B-2) would add: gzip of
// compressible responses, computed once per path and cached as a proxy would.
async function gzipProxy(upstream) {
  const cache = new Map();
  const proxy = createServer(async (req, res) => {
    const response = await fetch(upstream + req.url, { method: req.method, headers: { ...req.headers, host: new URL(upstream).host }, redirect: "manual" });
    const headers = Object.fromEntries(response.headers);
    delete headers["content-length"];
    delete headers["content-encoding"];
    let body = Buffer.from(await response.arrayBuffer());
    const type = headers["content-type"] ?? "";
    if (/gzip/.test(req.headers["accept-encoding"] ?? "") && /javascript|wasm|json|css|html|text/.test(type)) {
      const key = req.url + ":" + body.length;
      if (!cache.has(key)) cache.set(key, gzipSync(body));
      body = cache.get(key);
      headers["content-encoding"] = "gzip";
      headers.vary = "Accept-Encoding";
    }
    res.writeHead(response.status, headers).end(body);
  });
  await new Promise((ready) => proxy.listen(0, "127.0.0.1", ready));
  return { origin: "http://127.0.0.1:" + proxy.address().port, close: () => proxy.close() };
}

const runs = Number(process.env.RUNS ?? 7);
const targets = [
  ["web/ (frozen)", null],
  ["nsh shell", "../shell/.nsh/out/Shell"],
];
const profiles = {
  loopback: null,
  // A slow home link: 10 Mbit/s down, 40 ms round trip.
  "10Mbit/40ms": { offline: false, latency: 40, downloadThroughput: 1_250_000, uploadThroughput: 625_000 },
};
const median = (values) => values.toSorted((a, b) => a - b)[Math.floor(values.length / 2)];

const browser = await chromium.launch();
const results = [];
try {
  for (const [label, bundle] of targets) {
    const server = await launch(bundle);
    try {
      await server.bootstrap("probe-admin", "Lumilio-E2E-2026!");
      const proxy = await gzipProxy(server.origin);
      const variants = [...Object.entries(profiles).map(([p, c]) => [p, c, server.origin]),
        ["10Mbit/40ms + gzip proxy", profiles["10Mbit/40ms"], proxy.origin]];
      // Warm the proxy's cache so samples measure transfer, not compression.
      await fetch(proxy.origin + "/login", { headers: { "accept-encoding": "gzip" } });
      for (const [profile, conditions, origin] of variants) {
        const samples = [];
        for (let i = 0; i < runs; i++) {
          const context = await browser.newContext({ locale: "en-US" });
          const page = await context.newPage();
          if (conditions) {
            const cdp = await context.newCDPSession(page);
            await cdp.send("Network.enable");
            await cdp.send("Network.emulateNetworkConditions", conditions);
          }
          const begin = Date.now();
          await page.goto(origin + "/login", { waitUntil: "commit" });
          await page.getByLabel("Username", { exact: true }).waitFor({ timeout: 60000 });
          const ready = Date.now() - begin;
          const stats = await page.evaluate(() => {
            const resources = performance.getEntriesByType("resource");
            const nav = performance.getEntriesByType("navigation")[0];
            const paint = performance.getEntriesByName("first-contentful-paint")[0];
            return {
              requests: resources.length + 1,
              transfer: resources.reduce((sum, r) => sum + r.transferSize, nav.transferSize),
              decoded: resources.reduce((sum, r) => sum + r.decodedBodySize, nav.decodedBodySize),
              fcp: paint ? paint.startTime : null,
            };
          });
          samples.push({ ready, ...stats });
          await context.close();
        }
        const row = {
          target: label,
          profile,
          readyMs: median(samples.map((s) => s.ready)),
          readyMin: Math.min(...samples.map((s) => s.ready)),
          readyMax: Math.max(...samples.map((s) => s.ready)),
          fcpMs: median(samples.map((s) => s.fcp ?? NaN)),
          requests: median(samples.map((s) => s.requests)),
          transferKB: Math.round(median(samples.map((s) => s.transfer)) / 1024),
          decodedKB: Math.round(median(samples.map((s) => s.decoded)) / 1024),
        };
        results.push(row);
        console.log(JSON.stringify(row));
      }
      proxy.close();
    } finally {
      await server.dispose();
    }
  }
} finally {
  await browser.close();
}
console.table(results);
