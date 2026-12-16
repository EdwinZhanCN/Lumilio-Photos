// S14 follow-up: first screen and "agent ready" over a 10 Mbit/s, 40 ms link
// for the split agent build (transcript behind import()) and a static build
// of the same app. Fresh context per sample, uncompressed like the frozen
// handler. Usage: node split.mjs <label>=<package dir>[,<query>[,<idle ms>]] ...
import { chromium } from "playwright";
import { serve } from "./static.mjs";

const runs = Number(process.env.RUNS ?? 5);
const median = (v) => v.toSorted((a, b) => a - b)[Math.floor(v.length / 2)];
const browser = await chromium.launch();
try {
  for (const arg of process.argv.slice(2)) {
    const at = arg.indexOf("=");
    const label = arg.slice(0, at), spec = arg.slice(at + 1);
    const [dir, query = "", idle = "300"] = spec.split(",");
    const server = await serve(dir);
    await new Promise((ready) => server.listen(0, "127.0.0.1", ready));
    const samples = [];
    for (let i = 0; i < runs; i++) {
      const context = await browser.newContext({ viewport: { width: 1280, height: 760 } });
      const page = await context.newPage();
      const cdp = await context.newCDPSession(page);
      await cdp.send("Network.enable");
      await cdp.send("Network.emulateNetworkConditions", { offline: false, latency: 40, downloadThroughput: 1_250_000, uploadThroughput: 625_000 });
      let bytes = 0;
      if (process.env.DEBUG) {
        page.on("request", (r) => console.log("  +" + (Date.now() - begin) + "ms start", r.url().replace(/^https?:\/\/[^/]+/, "")));
        page.on("requestfinished", (r) => console.log("  +" + (Date.now() - begin) + "ms done ", r.url().replace(/^https?:\/\/[^/]+/, "")));
      }
      page.on("console", (m) => { if (process.env.DEBUG && m.type() === "error") console.log("  console", m.text().slice(0, 200)); });
      page.on("requestfinished", async (r) => { const s = await r.sizes().catch(() => null); if (s) bytes += s.responseBodySize + s.responseHeadersSize; });
      var begin = Date.now();
      await page.goto("http://127.0.0.1:" + server.address().port + "/" + query, { waitUntil: "commit" });
      await page.getByRole("button", { name: process.env.OPEN ?? "Open agent" }).waitFor({ timeout: 120000 });
      const first = Date.now() - begin;
      const firstBytes = bytes;
      await page.waitForTimeout(Number(idle));
      const pressed = Date.now();
      if (process.env.DEBUG) console.log("  +" + (pressed - begin) + "ms PRESS");
      await page.getByRole("button", { name: process.env.OPEN ?? "Open agent" }).click();
      await page.getByText(new RegExp(process.env.READY ?? "^Agent ")).filter({ visible: true }).first().waitFor({ timeout: 120000 });
      const open = Date.now() - pressed;
      if (process.env.DEBUG) console.log("  +" + (Date.now() - begin) + "ms AGENT VISIBLE");
      await page.waitForTimeout(500);
      samples.push({ first, open, firstKB: firstBytes / 1024, totalKB: bytes / 1024 });
      await context.close();
    }
    console.log(JSON.stringify({
      build: label, firstScreenMs: median(samples.map((s) => s.first)), agentOpenMs: median(samples.map((s) => s.open)),
      firstScreenKB: Math.round(median(samples.map((s) => s.firstKB))), afterAgentKB: Math.round(median(samples.map((s) => s.totalKB))),
    }));
    server.close();
  }
} finally {
  await browser.close();
}
