// S9: the frozen develop shader as a ShaderEffect, checked pixel by pixel
// against the CPU port, and frame times while the exposure slider drags.
import assert from "node:assert/strict";
import { mkdir, writeFile } from "node:fs/promises";
import { chromium } from "playwright";
import { develop } from "./develop-cpu.mjs";
import { decode, encode } from "./png.mjs";
import { serve } from "./static.mjs";

const dir = "../studio/.nsh/out/Studio";
const W = 640, H = 480;
// Hue sweep left to right, brightness ramp top to bottom, 1 px checks in a band.
const hsv = (h, s, v) => { const f = (n) => { const k = (n + h * 6) % 6; return v - v * s * Math.max(0, Math.min(k, 4 - k, 1)); }; return [f(5), f(3), f(1)]; };
const source = encode(W, H, (x, y) => {
  if (y > 400 && y < 440) return (x + y) % 2 ? [230, 230, 230] : [30, 30, 30];
  return hsv(x / W, 0.2 + 0.8 * ((x * 7) % 64) / 64, 0.05 + 0.95 * (1 - y / H)).map((v) => Math.round(v * 255));
});
await mkdir(dir + "/img", { recursive: true });
await writeFile(dir + "/img/photo.png", source);
const img = decode(source);

const presets = {
  identity: {},
  edit: { exposure: 0.5, contrast: 30, highlights: -40, shadows: 30, whites: 10, blacks: -10, temperature: 20, tint: -10, vibrance: 25, saturation: 10, clarity: 20, sharpness: 30, noise_reduction: 10 },
  strong: { exposure: -0.7, contrast: -40, highlights: 50, shadows: -30, whites: -20, blacks: 30, temperature: -40, tint: 30, vibrance: -30, saturation: -20, clarity: -30, sharpness: 0, noise_reduction: 60 },
};
const names = ["exposure", "contrast", "highlights", "shadows", "whites", "blacks", "temperature", "tint", "vibrance", "saturation", "clarity", "sharpness", "noise_reduction"];
const server = await serve(dir);
await new Promise((ready) => server.listen(0, "127.0.0.1", ready));
const origin = "http://127.0.0.1:" + server.address().port;
// CHROME_ARGS picks the GL backend (S9 on the N100 iGPU: "--use-angle=gl-egl --ignore-gpu-blocklist --enable-gpu").
const browser = await chromium.launch({ args: (process.env.CHROME_ARGS ?? "").split(" ").filter(Boolean) });
const results = {};
const mean = (s) => { let t = 0; for (let i = 0; i < s.pixels.length; i += s.channels) t += s.pixels[i] + s.pixels[i + 1] + s.pixels[i + 2]; return t / (s.pixels.length / s.channels) / 3; };
// Drags the exposure thumb two thirds of the way right over about 1 s.
async function drag(page, before) {
  const thumb = await page.getByRole("slider", { name: "Exposure" }).boundingBox();
  const box = await page.getByTestId("exposure").boundingBox();
  await page.evaluate(() => {
    window.ft = [];
    let last;
    const tick = (now) => { if (last) window.ft.push(now - last); last = now; window.raf = requestAnimationFrame(tick); };
    window.raf = requestAnimationFrame(tick);
  });
  const cx = thumb.x + thumb.width / 2, cy = thumb.y + thumb.height / 2;
  await page.mouse.move(cx, cy);
  await page.mouse.down();
  for (let i = 0; i <= 60; i++) {
    await page.mouse.move(cx + (i / 60) * (box.x + box.width * 0.9 - cx), cy);
    await page.waitForTimeout(16);
  }
  await page.mouse.up();
  await page.waitForTimeout(500);
  const frames = await page.evaluate(() => { cancelAnimationFrame(window.raf); return window.ft; });
  frames.sort((a, b) => a - b);
  const status = await page.getByText(/^Studio /).filter({ visible: true }).first().textContent();
  const after = decode(await page.getByTestId("preview").screenshot());
  return { status, frames: frames.length, p50: frames[Math.floor(frames.length / 2)], p95: frames[Math.ceil(frames.length * 0.95) - 1], max: frames.at(-1), meanBefore: +mean(before).toFixed(1), meanAfter: +mean(after).toFixed(1) };
}
try {
  for (const [label, p] of Object.entries(presets)) {
    const params = Object.fromEntries(names.map((n) => [n, p[n] ?? 0]));
    const page = await browser.newPage({ viewport: { width: 1000, height: 640 }, deviceScaleFactor: 1 });
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    page.on("console", (m) => { if (m.type() === "error") errors.push(m.text().slice(0, 200)); });
    await page.goto(`${origin}/?p=${encodeURIComponent(JSON.stringify(params))}`);
    await page.getByRole("button", { name: "Open studio" }).click();
    await page.getByText(/^Studio /).filter({ visible: true }).first().waitFor();
    await page.waitForTimeout(1500);
    const shot = decode(await page.getByTestId("preview").screenshot());
    const ref = develop(img, params);
    let sum = 0, max = 0, within2 = 0, n = 0;
    for (let y = 2; y < H - 2; y++) {
      for (let x = 2; x < W - 2; x++) {
        for (let k = 0; k < 3; k++) {
          const d = Math.abs(shot.pixels[(y * shot.w + x) * shot.channels + k] - ref[(y * W + x) * 3 + k]);
          sum += d; max = Math.max(max, d); if (d <= 2) within2++; n++;
        }
      }
    }
    results[label] = { size: `${shot.w}x${shot.h}`, mae: +(sum / n).toFixed(3), max, within2: +(within2 / n * 100).toFixed(2), errors };
    console.log(label, JSON.stringify(results[label]));
    if (label === "identity") {
      results.drag = await drag(page, shot);
      console.log("drag develop", JSON.stringify(results.drag));
      const gl = await page.evaluate(() => {
        const c = document.createElement("canvas").getContext("webgl2");
        const ext = c && c.getExtension("WEBGL_debug_renderer_info");
        return c ? c.getParameter(ext ? ext.UNMASKED_RENDERER_WEBGL : c.RENDERER) : "no webgl2";
      });
      const gpu = await page.evaluate(async () => (navigator.gpu ? (await navigator.gpu.requestAdapter())?.info?.description ?? "adapter none" : "no webgpu"));
      console.log("renderer", gl, "|", gpu);
      const trivial = await browser.newPage({ viewport: { width: 1000, height: 640 }, deviceScaleFactor: 1 });
      await trivial.goto(`${origin}/?trivial=1`);
      await trivial.getByRole("button", { name: "Open studio" }).click();
      await trivial.getByText(/^Studio /).filter({ visible: true }).first().waitFor();
      await trivial.waitForTimeout(1500);
      results.dragTrivial = await drag(trivial, decode(await trivial.getByTestId("preview").screenshot()));
      console.log("drag trivial", JSON.stringify(results.dragTrivial));
      await trivial.close();
    }
    await page.close();
  }
  assert.ok(results.edit.mae < 2, "Preview drifts from the CPU develop");
  console.log("S9 studio probe done");
} finally {
  await browser.close();
  server.close();
}
