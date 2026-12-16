// S11: a multi-GB progressive WebM behind a Range-capable loopback server,
// seek latency through <Video>, and gaps in an AudioPlayer queue.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { createReadStream, existsSync, statSync } from "node:fs";
import { mkdir } from "node:fs/promises";
import { createServer } from "node:http";
import { homedir } from "node:os";
import { join } from "node:path";
import { chromium } from "playwright";
import { serve } from "./static.mjs";

const dir = "../media/.nsh/out/Media";
// On disk, not /tmp: Fedora mounts /tmp as a small tmpfs.
const cache = process.env.MEDIA_CACHE ?? join(homedir(), ".cache", "lumilio-s11");
const minutes = Number(process.env.MINUTES ?? 30);
await mkdir(cache, { recursive: true });
const long = join(cache, `long-${minutes}.webm`);
if (!existsSync(long)) {
  const seg = join(cache, "seg.webm");
  // 60 s of 1280×720 test pattern at about 10 Mbit/s, then stream-copied.
  execFileSync("ffmpeg", ["-y", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=30", "-t", "60",
    "-c:v", "libvpx-vp9", "-b:v", "10M", "-minrate", "10M", "-maxrate", "10M", "-deadline", "realtime", "-cpu-used", "8", "-g", "60", seg]);
  execFileSync("ffmpeg", ["-y", "-loglevel", "error", "-stream_loop", String(minutes - 1), "-i", seg, "-c", "copy", long]);
}
for (let i = 0; i < 3; i++) {
  const track = join(cache, `t${i}.webm`);
  if (!existsSync(track)) {
    execFileSync("ffmpeg", ["-y", "-loglevel", "error", "-f", "lavfi", "-i", `sine=frequency=${440 + i * 110}:duration=4`, "-c:a", "libopus", track]);
  }
}
const size = statSync(long).size;
let rangeRequests = 0;
const files = { "/media/long.webm": long, "/media/t0.webm": join(cache, "t0.webm"), "/media/t1.webm": join(cache, "t1.webm"), "/media/t2.webm": join(cache, "t2.webm") };
const app = await serve(dir);
const appHandler = app.listeners("request")[0];
const server = createServer((req, res) => {
  const path = new URL(req.url, "http://x").pathname;
  const file = files[path];
  if (!file) return appHandler(req, res);
  const total = statSync(file).size;
  const match = /bytes=(\d*)-(\d*)/.exec(req.headers.range ?? "");
  if (!match) {
    res.writeHead(200, { "Content-Type": "video/webm", "Content-Length": total, "Accept-Ranges": "bytes" });
    return createReadStream(file).pipe(res);
  }
  rangeRequests++;
  const start = match[1] ? Number(match[1]) : total - Number(match[2]);
  const end = match[1] && match[2] ? Number(match[2]) : total - 1;
  res.writeHead(206, { "Content-Type": "video/webm", "Content-Length": end - start + 1, "Content-Range": `bytes ${start}-${end}/${total}`, "Accept-Ranges": "bytes" });
  createReadStream(file, { start, end }).pipe(res);
});
await new Promise((ready) => server.listen(0, "127.0.0.1", ready));
const browser = await chromium.launch();
try {
  const page = await browser.newPage({ viewport: { width: 1280, height: 760 } });
  page.on("pageerror", (e) => console.error("pageerror", e.message));
  await page.goto("http://127.0.0.1:" + server.address().port);
  const status = page.getByText(/^Media /).filter({ visible: true }).first();
  const state = async () => Object.fromEntries((await status.textContent()).slice(6).split(" ").map((p) => p.split("=")));
  const until = async (test, label, timeout = 30000) => {
    const deadline = Date.now() + timeout;
    for (;;) {
      const s = await state();
      if (test(s)) return s;
      if (Date.now() > deadline) throw new Error(`${label}: ${JSON.stringify(s)}`);
      await page.waitForTimeout(50);
    }
  };
  await page.getByRole("button", { name: "Play" }).click();
  const playing = await until((s) => Number(s.t) > 0.5 && Number(s.d) > 0, "Playback");
  const seeks = [];
  for (const [label, fraction] of [["Seek 50", 0.5], ["Seek 90", 0.9], ["Seek 10", 0.1]]) {
    const d = Number((await state()).d);
    const target = d * fraction;
    const started = Date.now();
    await page.getByRole("button", { name: label }).click();
    // Landed: the clock is past the target and advancing.
    const landed = await until((s) => Number(s.t) >= target && Number(s.t) < target + 5, label);
    const t0 = Number(landed.t);
    await until((s) => Number(s.t) > t0 + 0.5, label + " advancing");
    seeks.push({ label, ms: Date.now() - started, target: Math.round(target) });
  }
  await page.getByRole("button", { name: "Queue" }).click();
  const queue = await until((s) => s.audio === "done" || s.audio.startsWith("error"), "Audio queue", 30000);
  const result = { sizeGB: +(size / 1e9).toFixed(2), duration: playing.d, seeks, rangeRequests, audio: queue.audio, gapsMs: queue.gaps, failure: queue.failure };
  console.log(result);
  assert.equal(queue.audio, "done");
  assert.ok(seeks.every((s) => s.ms < 5000), "A seek took over 5 s");
  console.log("S11 media probe passed");
} finally {
  await browser.close();
  server.close();
}
