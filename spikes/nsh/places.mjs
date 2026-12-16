// S10: the Places WebView behind the frozen Server (its COOP/COEP headers):
// tiles load, the map pans, clusters expand and a photo marker opens through
// the postMessage bridge.
import assert from "node:assert/strict";
import { chromium } from "playwright";
import { launch } from "./server.mjs";

const server = await launch("../places/.nsh/out/Places");
const browser = await chromium.launch();
try {
  const page = await browser.newPage({ viewport: { width: 1280, height: 760 } });
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  page.on("console", (m) => { if (m.type() === "error") console.error("console", m.text()); });
  await page.goto(server.origin + "/");
  const status = page.getByText(/^Places /).filter({ visible: true }).first();
  const state = async () => Object.fromEntries((await status.textContent()).slice(7).split(" ").map((p) => p.split("=")));
  const until = async (test, label, timeout = 30000) => {
    const deadline = Date.now() + timeout;
    for (;;) {
      const s = await state().catch(() => ({}));
      if (test(s)) return s;
      if (Date.now() > deadline) throw new Error(`${label}: ${JSON.stringify(s)}`);
      await page.waitForTimeout(200);
    }
  };
  const first = await until((s) => Number(s.tiles) > 0 || Number(s.tileErrors) > 0, "Tiles");
  const pageIsolated = await page.evaluate(() => crossOriginIsolated);
  let frame;
  for (const f of page.frames()) {
    if (f !== page.mainFrame() && await f.evaluate(() => Boolean(document.getElementById("m") && window.map)).catch(() => false)) frame = f;
  }
  assert.ok(frame, `No map frame among ${page.frames().length} frames`);
  const frameInfo = await frame.evaluate(() => ({ url: location.href.slice(0, 40), isolated: self.crossOriginIsolated }));
  // Pan with the mouse.
  const box = await page.getByTestId("map").boundingBox();
  const before = await frame.evaluate(() => map.getCenter());
  await page.mouse.move(box.x + 600, box.y + 300);
  await page.mouse.down();
  await page.mouse.move(box.x + 400, box.y + 250, { steps: 10 });
  await page.mouse.up();
  await page.waitForTimeout(500);
  const after = await frame.evaluate(() => map.getCenter());
  // Expand clusters until a photo marker shows, then open it.
  let steps = 0;
  while ((await frame.locator(".p").count()) === 0 && steps++ < 12) {
    await frame.locator(".c").first().click();
    await page.waitForTimeout(400);
  }
  const zoomed = await state();
  await frame.locator(".p").first().click();
  const opened = await until((s) => s.opened !== "none", "Open marker", 5000);
  const result = { first, pageIsolated, frameInfo, panned: before.lng !== after.lng, clusterClicks: steps, zoom: zoomed.zoom, opened: opened.opened, tiles: opened.tiles, tileErrors: opened.tileErrors, errors };
  console.log(result);
  assert.ok(Number(opened.tiles) > 0, "No tile loaded");
  assert.ok(result.panned);
  assert.match(opened.opened, /^\d+$/);
  console.log("S10 places probe passed");
} finally {
  await browser.close();
  await server.dispose();
}
