import assert from "node:assert/strict";
import { mkdir, mkdtemp, open, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { chromium } from "playwright";
import { observeWorker } from "./worker-memory.mjs";
import { serve } from "./static.mjs";
import { initSync, StreamingHasher } from "../../web/src/wasm/blake3/blake3_wasm.js";

initSync({ module: await readFile("../../web/src/wasm/blake3/blake3_wasm_bg.wasm") });
const smoke = process.argv.includes("--smoke");
const size = smoke ? 13_000_001 : 5_000_000_000;
const count = smoke ? 107 : 2000;
const scratch = await mkdtemp(join(tmpdir(), "lumilio-spike-"));
const path = join(scratch, "sample.bin");
const folder = join(scratch, "album");
const received = [];
let bytes = 0;
let hash = new StreamingHasher();
let peakChunk = 0;
const server = await serve("../upload/.nsh/out/Upload", async (req, res, url) => {
  if (url !== `/sink/${received.length}/${bytes}`) return res.writeHead(409).end();
  let chunk = 0;
  for await (const buffer of req) {
    hash.update(buffer);
    bytes += buffer.length;
    chunk += buffer.length;
  }
  peakChunk = Math.max(peakChunk, chunk);
  const digest = req.headers["x-content-hash"];
  if (digest) {
    const actual = hash.finalize();
    hash = new StreamingHasher();
    if (digest !== actual) return res.writeHead(422).end();
    received.push({ bytes, digest });
    bytes = 0;
  }
  res.writeHead(204).end();
});
const browser = await chromium.launch();
try {
  const file = await open(path, "wx");
  await file.truncate(size);
  await file.write(Buffer.from("end"), 0, 3, size - 3);
  await file.close();
  await mkdir(join(folder, "nested"), { recursive: true });
  for (let i = 0; i < count; i++) {
    await writeFile(join(folder, i % 10 ? "" : "nested", String(i)), String(i).padStart(8, "0"));
  }
  await new Promise((ready) => server.listen(0, "127.0.0.1", ready));
  const page = await browser.newPage();
  const workerUsage = await observeWorker(browser);
  const cdp = await page.context().newCDPSession(page);
  page.on("pageerror", console.error);
  page.on("console", (msg) => { if (msg.type() === "error") console.error(msg.text()); });
  await page.goto("http://127.0.0.1:" + server.address().port);
  await page.getByRole("button", { name: "File" }).waitFor();
  let picked;
  for (const kind of ["File", "Folder", "Drop"]) {
    received.length = 0;
    peakChunk = 0;
    const n = kind === "File" ? 1 : count;
    const total = n === 1 ? size : count * 8;
    await page.evaluate(() => {
      window.tasks = [];
      window.observer = new PerformanceObserver((list) => {
        window.tasks.push(...list.getEntries().map((entry) => entry.duration));
      });
      window.observer.observe({ type: "longtask" });
    });
    const start = Date.now();
    const baseline = await cdp.send("Runtime.getHeapUsage");
    const samples = [];
    const workerSamples = [];
    if (kind === "Drop") {
      // Use the parent folder as the drag payload to exercise directory traversal.
      for (const type of ["dragEnter", "dragOver", "drop"]) {
        await cdp.send("Input.dispatchDragEvent", {
          type, x: 160, y: 180, data: { items: [], files: [folder], dragOperationsMask: 1 },
        });
      }
    } else {
      const chooser = page.waitForEvent("filechooser");
      await page.getByRole("button", { name: kind }).click();
      await (await chooser).setFiles(kind === "File" ? path : folder);
    }
    const expected = "Complete " + n + " " + total;
    let sawProgress = false;
    while (Date.now() - start < 300000) {
      const status = await page.locator("body").innerText();
      if (status.includes("Error")) throw new Error(status);
      if (status.includes("Sending")) sawProgress = true;
      if (received.length === n && status.includes(expected)) break;
      samples.push(await cdp.send("Runtime.getHeapUsage"));
      const worker = await workerUsage();
      if (worker) workerSamples.push(worker);
      await page.waitForTimeout(150);
    }
    await page.getByText(expected, { exact: true }).filter({ visible: true }).first().waitFor({ timeout: 1000 });
    assert.equal(received.length, n);
    assert.equal(received.reduce((sum, f) => sum + f.bytes, 0), total);
    assert.equal(new Set(received.map((f) => f.digest)).size, n);
    if (kind === "Folder") picked = received.map((f) => f.digest).sort();
    if (kind === "Drop") assert.deepEqual(received.map((f) => f.digest).sort(), picked);
    assert.ok(peakChunk <= 5 * 1024 * 1024);
    const tasks = await page.evaluate(() => {
      window.observer.disconnect();
      return window.tasks;
    });
    console.log({
      kind, total, n, peakChunk, elapsedMs: Date.now() - start, sawProgress,
      heapGrowth: Math.max(0, ...samples.map((s) => s.usedSize - baseline.usedSize)),
      backingGrowth: Math.max(0, ...samples.map((s) => s.backingStorageSize - baseline.backingStorageSize)),
      workerSamples: workerSamples.length,
      workerHeap: Math.max(...workerSamples.map((s) => s.usedSize)),
      workerBacking: Math.max(...workerSamples.map((s) => s.backingStorageSize)),
      // First, median and last backing samples: a plateau, not growth with bytes sent.
      workerBackingTrend: [0, 0.5, 1].map((q) => workerSamples.map((s) => s.backingStorageSize)[Math.min(workerSamples.length - 1, Math.floor(q * workerSamples.length))]),
      workerEmbedderHeap: Math.max(...workerSamples.map((s) => s.embedderHeapUsedSize)),
      longTasks: tasks.length, longestMs: Math.max(0, ...tasks),
    });
    if (!smoke) {
      assert.ok(sawProgress);
      assert.ok(workerSamples.length > 0);
    }
  }
} finally {
  hash.free();
  await browser.close();
  server.close();
  await rm(scratch, { recursive: true });
}
