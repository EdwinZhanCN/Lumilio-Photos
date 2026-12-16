// S3: does the overlay photo morph from its tile? Samples the overlay's and
// the tile's frames every animation frame on open and on close, for
// sharedElement and sharedBounds, unscrolled and with the tile clipped by the
// list's top edge. Reuses the viewer probe's images.
import { cp } from "node:fs/promises";
import { chromium } from "playwright";
import { serve } from "./static.mjs";

const dir = "../shared/.nsh/out/Shared";
await cp("../viewer/.nsh/out/Viewer/img", dir + "/img", { recursive: true });
const server = await serve(dir);
await new Promise((ready) => server.listen(0, "127.0.0.1", ready));
const origin = "http://127.0.0.1:" + server.address().port;
const browser = await chromium.launch();
const round = (r) => r && { x: Math.round(r.x), y: Math.round(r.y), w: Math.round(r.width), h: Math.round(r.height) };
try {
  for (const mode of ["element", "bounds"]) {
    for (const scrolled of [false, true]) {
      const page = await browser.newPage({ viewport: { width: 1280, height: 760 } });
      await page.goto(`${origin}/?mode=${mode}`);
      await page.getByTestId("tile-1").waitFor();
      await page.waitForTimeout(500);
      if (scrolled) {
        await page.mouse.move(640, 400);
        await page.mouse.wheel(0, 330);
        await page.waitForTimeout(600);
      }
      const id = scrolled ? 6 : 1;
      const tile = round(await page.getByTestId(`tile-${id}`).boundingBox());
      const grid = round(await page.getByTestId("grid").boundingBox());
      const sample = (testId) => page.evaluate((testId) => {
        window.rects = [];
        const tick = () => {
          const el = document.querySelector(`[data-testid="${testId}"]`);
          if (el) { const r = el.getBoundingClientRect(); window.rects.push([r.x, r.y, r.width, r.height].map(Math.round)); }
          window.sampler = requestAnimationFrame(tick);
        };
        window.sampler = requestAnimationFrame(tick);
      }, testId);
      const collect = () => page.evaluate(() => { cancelAnimationFrame(window.sampler); return window.rects; });
      await sample("overlay-photo");
      await page.getByTestId(`tile-${id}`).click();
      await page.waitForTimeout(700);
      const opening = await collect();
      await sample(`tile-${id}`);
      await page.getByTestId("overlay-photo").click();
      await page.waitForTimeout(700);
      const closing = await collect();
      const distinct = (rects) => new Set(rects.map((r) => r.join(","))).size;
      console.log(JSON.stringify({
        mode, scrolled, tile, gridTop: grid.y,
        open: { frames: opening.length, distinct: distinct(opening), first: opening[0], mid: opening[Math.floor(opening.length / 4)], last: opening.at(-1) },
        close: { frames: closing.length, distinct: distinct(closing), first: closing[0], last: closing.at(-1) },
      }));
      await page.close();
    }
  }
} finally {
  await browser.close();
  server.close();
}
