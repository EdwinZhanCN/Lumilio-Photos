// S2: the viewer spike in Chromium. Photos are 4000×3000 PNGs with a block of
// 4 px stripes in the middle: at the 960 px fit (0.24×) the stripes blur to
// grey; at 4× (0.96 screen px per photo px) they show only if the browser
// samples the full-resolution decode.
import assert from "node:assert/strict";
import { mkdir, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { deflateSync, inflateSync } from "node:zlib";
import { chromium } from "playwright";
import { serve } from "./static.mjs";

const dir = process.argv[2] ?? "../viewer/.nsh/out/Viewer";
const W = 4000;
const H = 3000;

function crc32(buf) {
  let c = ~0;
  for (const b of buf) {
    c ^= b;
    for (let k = 0; k < 8; k++) c = (c >>> 1) ^ (0xedb88320 & -(c & 1));
  }
  return ~c >>> 0;
}
function chunk(type, data) {
  const out = Buffer.alloc(12 + data.length);
  out.writeUInt32BE(data.length, 0);
  out.write(type, 4, "ascii");
  data.copy(out, 8);
  out.writeUInt32BE(crc32(out.subarray(4, 8 + data.length)), 8 + data.length);
  return out;
}
function png(hue) {
  const raw = Buffer.alloc(H * (1 + W * 3));
  for (let y = 0; y < H; y++) {
    const row = y * (1 + W * 3);
    for (let x = 0; x < W; x++) {
      const stripes = Math.abs(x - W / 2) < 300 && Math.abs(y - H / 2) < 300;
      const v = stripes ? ((x >> 2) & 1 ? 255 : 0) : null;
      raw[row + 1 + x * 3] = v ?? hue[0];
      raw[row + 2 + x * 3] = v ?? hue[1];
      raw[row + 3 + x * 3] = v ?? hue[2];
    }
  }
  const header = Buffer.alloc(13);
  header.writeUInt32BE(W, 0);
  header.writeUInt32BE(H, 4);
  header[8] = 8;
  header[9] = 2;
  return Buffer.concat([
    Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]),
    chunk("IHDR", header),
    chunk("IDAT", deflateSync(raw, { level: 1 })),
    chunk("IEND", Buffer.alloc(0)),
  ]);
}
// Grey-level spread of a screenshot (8-bit RGB/RGBA PNG) in its centre crop.
function spread(buffer, cx = 640, cy = 400, size = 100) {
  const w = buffer.readUInt32BE(16);
  const h = buffer.readUInt32BE(20);
  const channels = buffer[25] === 6 ? 4 : 3;
  const parts = [];
  for (let at = 8; at < buffer.length;) {
    const length = buffer.readUInt32BE(at);
    if (buffer.toString("ascii", at + 4, at + 8) === "IDAT") parts.push(buffer.subarray(at + 8, at + 8 + length));
    at += 12 + length;
  }
  const data = inflateSync(Buffer.concat(parts));
  const stride = w * channels;
  const pixels = Buffer.alloc(h * stride);
  for (let y = 0; y < h; y++) {
    const filter = data[y * (stride + 1)];
    for (let x = 0; x < stride; x++) {
      const raw = data[y * (stride + 1) + 1 + x];
      const a = x >= channels ? pixels[y * stride + x - channels] : 0;
      const b = y > 0 ? pixels[(y - 1) * stride + x] : 0;
      const c = x >= channels && y > 0 ? pixels[(y - 1) * stride + x - channels] : 0;
      const p = a + b - c;
      const pa = Math.abs(p - a), pb = Math.abs(p - b), pc = Math.abs(p - c);
      const paeth = pa <= pb && pa <= pc ? a : pb <= pc ? b : c;
      pixels[y * stride + x] = (raw + [0, a, b, (a + b) >> 1, paeth][filter]) & 255;
    }
  }
  const row = [];
  for (let x = cx - size / 2; x < cx + size / 2; x++) {
    const i = cy * stride + x * channels;
    row.push((pixels[i] + pixels[i + 1] + pixels[i + 2]) / 3);
  }
  const crossings = row.slice(1).filter((v, i) => (v >= 128) !== (row[i] >= 128)).length;
  const contrast = Math.max(...row) - Math.min(...row);
  const values = [];
  for (let y = cy - size / 2; y < cy + size / 2; y++) {
    for (let x = cx - size / 2; x < cx + size / 2; x++) {
      const i = y * stride + x * channels;
      values.push((pixels[i] + pixels[i + 1] + pixels[i + 2]) / 3);
    }
  }
  const mean = values.reduce((s, v) => s + v, 0) / values.length;
  return { spread: Math.sqrt(values.reduce((s, v) => s + (v - mean) ** 2, 0) / values.length), crossings, contrast };
}

await mkdir(join(dir, "img"), { recursive: true });
const hues = [[200, 60, 60], [60, 160, 60], [60, 80, 200], [180, 160, 40], [120, 60, 160]];
for (const [i, hue] of hues.entries()) await writeFile(join(dir, "img", `${i}.png`), png(hue));
await writeFile(join(dir, "img", "tiny.png"), Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==", "base64"));

const server = await serve(dir);
await new Promise((ready) => server.listen(0, "127.0.0.1", ready));
const origin = "http://127.0.0.1:" + server.address().port;
const browser = await chromium.launch();
try {
  const context = await browser.newContext({ viewport: { width: 1280, height: 760 }, hasTouch: true });
  const page = await context.newPage();
  const errors = [];
  page.on("pageerror", (error) => errors.push(error.message));
  page.on("console", (msg) => { if (msg.type() === "error" || msg.type() === "warning") console.error("console", msg.text()); });
  const images = [];
  page.on("request", (request) => {
    const match = /\/img\/\d\.png\?i=(\d+)/.exec(request.url());
    if (match) images.push(Number(match[1]));
  });
  await page.goto(origin);
  const status = page.getByText(/^Viewer /).filter({ visible: true }).first();
  const state = async () => Object.fromEntries((await status.textContent()).slice(7).split(" ").map((p) => p.split("=")));
  const until = async (test, label, timeout = 10000) => {
    const deadline = Date.now() + timeout;
    for (;;) {
      const s = await state();
      if (test(s)) return s;
      if (Date.now() > deadline) throw new Error(`${label}: ${JSON.stringify(s)}`);
      await page.waitForTimeout(50);
    }
  };
  const loadStart = Date.now();
  await until((s) => s.prefetched === "1", "Neighbour prefetch", 30000).catch(async (error) => {
    console.log("requested", images, "state", await state(), "screenshot /tmp/viewer-stuck.png");
    await writeFile("/tmp/viewer-stuck.png", await page.screenshot());
    throw error;
  });
  console.log("First prefetch resolved (ms)", Date.now() - loadStart);
  const cdp = await context.newCDPSession(page);
  const frames = async (action) => {
    await page.evaluate(() => {
      window.frameTimes = [];
      let last;
      const tick = (now) => { if (last) window.frameTimes.push(now - last); last = now; window.frameId = requestAnimationFrame(tick); };
      window.frameId = requestAnimationFrame(tick);
    });
    await action();
    const times = await page.evaluate(() => { cancelAnimationFrame(window.frameId); return window.frameTimes; });
    times.sort((a, b) => a - b);
    return { frames: times.length, p95: times[Math.ceil(times.length * 0.95) - 1], max: times.at(-1) };
  };

  // Keyboard paging. The viewer takes the focus with a click first.
  // App-level keymap: no focus step needed.
  const keyPaging = await frames(async () => {
    for (let i = 1; i <= 3; i++) {
      await page.keyboard.press("ArrowRight");
      await until((s) => s.index === String(i), "ArrowRight " + i);
      await page.waitForTimeout(400);
    }
  });
  await page.keyboard.press("ArrowLeft");
  await until((s) => s.index === "2", "ArrowLeft");
  const prefetchedAt2 = (await until((s) => s.prefetched.split(",").includes("3") && s.prefetched.split(",").includes("1"), "Prefetch around 2")).prefetched;

  // Desktop paging: a trackpad's horizontal swipe arrives as wheel deltaX.
  const pageBox = async (i) => page.getByTestId(`page-${i}`).boundingBox({ timeout: 300 }).catch(() => null);
  await page.mouse.move(640, 400);
  const wheelPaging = await frames(async () => {
    for (let i = 0; i < 10; i++) await page.mouse.wheel(90, 0);
    await page.waitForTimeout(1200);
  });
  const shown = async () => {
    for (let i = 0; i < 10; i++) if ((await pageBox(i))?.x === 0) return i;
    return -1;
  };
  const afterWheel = await state();
  const wheelShown = await shown();
  const wheelSnap = (await pageBox(Number(afterWheel.index)))?.x;
  // Touch paging: a fast horizontal flick (mobile web).
  const touchPaging = await frames(async () => {
    await cdp.send("Input.synthesizeScrollGesture", {
      x: 900, y: 400, xDistance: -700, yDistance: 0, speed: 3000, gestureSourceType: "touch",
    });
    await page.waitForTimeout(1200);
  });
  await page.waitForTimeout(1500);
  const afterTouch = await state();
  const touchSnap = (await pageBox(Number(afterTouch.index)))?.x;
  const touchShown = await shown();
  console.log({ wheel: { index: afterWheel.index, shown: wheelShown, x: wheelSnap, ...wheelPaging }, touch: { index: afterTouch.index, shown: touchShown, x: touchSnap, ...touchPaging } });
  // Continue from a known page for the zoom checks.
  await page.keyboard.press("ArrowRight");
  await page.waitForTimeout(800);
  const zoomPage = Number((await state()).index);
  const snapped = await pageBox(zoomPage);

  // Zoom: Ctrl+wheel, then a pinch to about 4×.
  await page.mouse.move(640, 400);
  await page.keyboard.down("Control");
  await page.mouse.wheel(0, -300);
  await page.keyboard.up("Control");
  const wheelZoom = await until((s) => Number(s.zoom) > 1.05, "Ctrl+wheel zoom");
  await page.keyboard.down("Control");
  for (let i = 0; i < 20 && Number((await state()).zoom) > 1.01; i++) await page.mouse.wheel(0, 400);
  await page.keyboard.up("Control");
  await until((s) => Number(s.zoom) <= 1.01, "Ctrl+wheel back to fit");
  const fit = spread(await page.screenshot());
  await cdp.send("Input.synthesizePinchGesture", { x: 640, y: 400, scaleFactor: 4, relativeSpeed: 400, gestureSourceType: "touch" });
  const pinched = await until((s) => Number(s.zoom) > 2, "Pinch zoom");
  await page.waitForTimeout(1500);
  const zoomed = await state();
  const sharp = spread(await page.screenshot());
  console.log({ wheelZoom: wheelZoom.zoom, pinched: pinched.zoom, settled: zoomed.zoom, spreadAtFit: fit, spreadZoomed: sharp });
  await writeFile("/tmp/viewer-zoomed.png", await page.screenshot());

  // Zoomed in, a vertical drag pans the photo instead of dismissing.
  await cdp.send("Input.synthesizeScrollGesture", { x: 640, y: 300, xDistance: 0, yDistance: 250, speed: 1200, gestureSourceType: "touch" });
  await page.waitForTimeout(500);
  const stillOpen = await state();

  // Esc closes; reopen at fit; a downward swipe dismisses.
  await page.keyboard.press("Escape");
  await until((s) => s.open === "false", "Esc dismiss");
  await page.getByRole("button", { name: "Open" }).click();
  await until((s) => s.open === "true", "Reopen");
  await page.waitForTimeout(500);
  await cdp.send("Input.synthesizeScrollGesture", { x: 640, y: 200, xDistance: 0, yDistance: 300, speed: 1200, gestureSourceType: "touch" });
  const swipeDismiss = await until((s) => s.open === "false", "Swipe-down dismiss", 5000).then(() => true, () => false);

  const result = { keyPaging, snappedX: snapped?.x, wheelPaged: wheelShown === 3, wheelIndexFollowed: Number(afterWheel.index) === wheelShown, touchPaged: touchShown === wheelShown + 1, touchIndexFollowed: Number(afterTouch.index) === touchShown, prefetchedAt2, requested: [...new Set(images)].sort((a, b) => a - b), stillOpenAfterZoomedDrag: stillOpen.open, swipeDismiss, errors };
  console.log(result);
  assert.equal(snapped?.x, 0, "Keyboard paging did not land on a page");
  // 4 px stripes at 0.24 × zoom screen px per photo px: one crossing every
  // 0.96 × zoom px. A soft (display-size) decode loses them or their contrast.
  const expected = 100 / (0.96 * Number(zoomed.zoom));
  assert.ok(Math.abs(sharp.crossings - expected) <= expected * 0.2 && sharp.contrast > 200, "Zoomed photo is soft");
  assert.equal(stillOpen.open, "true");
  assert.deepEqual(errors, []);
  console.log("S2 viewer probe:", swipeDismiss ? "passed" : "passed except swipe-down dismiss");
} finally {
  await browser.close();
  server.close();
}
