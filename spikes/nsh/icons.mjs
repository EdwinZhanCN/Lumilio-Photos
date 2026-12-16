// S13 follow-up: does lumilio-ui's Icon (an SVG Image with `tint-current`)
// draw in the text colour? The gallery's icon row sits in `text-primary`.
import assert from "node:assert/strict";
import { chromium } from "playwright";
import { decode } from "./png.mjs";
import { serve } from "./static.mjs";

const server = await serve(process.argv[2] ?? "../../frontend/packages/ui/gallery/.nsh/out/lumilio-ui gallery");
await new Promise((ready) => server.listen(0, "127.0.0.1", ready));
const browser = await chromium.launch();
try {
  for (const scheme of ["light", "dark"]) {
    const page = await browser.newPage({ viewport: { width: 1200, height: 800 }, colorScheme: scheme });
    await page.goto("http://127.0.0.1:" + server.address().port);
    const row = page.getByTestId("icons");
    await row.waitFor();
    await page.waitForTimeout(800);
    const shot = decode(await row.screenshot());
    const background = [...shot.pixels.subarray(0, 3)];
    const inked = [];
    for (let i = 0; i < shot.pixels.length; i += shot.channels) {
      const px = [shot.pixels[i], shot.pixels[i + 1], shot.pixels[i + 2]];
      if (px.some((v, k) => Math.abs(v - background[k]) > 40)) inked.push(px);
    }
    const mean = [0, 1, 2].map((k) => Math.round(inked.reduce((s, p) => s + p[k], 0) / inked.length));
    // The accent is orange (oklch 62% 0.16 50 light, 74% 0.14 58 dark): red well above blue.
    const tinted = mean[0] - mean[2] > 60;
    console.log({ scheme, inkedPixels: inked.length, background, meanInk: mean, tinted });
    assert.ok(inked.length > 200, "No icon pixels drawn");
    assert.ok(tinted, "Icons are not drawn in the text colour");
    await page.close();
  }
  console.log("Icon tint check passed");
} finally {
  await browser.close();
  server.close();
}
