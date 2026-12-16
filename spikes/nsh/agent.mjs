// S12: frame times while a long reply streams into TextView; math, code and
// asset cards in the result; CJK IME composition in the RichEditor composer.
import assert from "node:assert/strict";
import { chromium } from "playwright";
import { serve } from "./static.mjs";

const server = await serve("../agent/.nsh/out/Agent");
await new Promise((ready) => server.listen(0, "127.0.0.1", ready));
const browser = await chromium.launch();
try {
  const page = await browser.newPage({ viewport: { width: 1280, height: 760 } });
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  page.on("console", (m) => { if (m.type() === "error" || m.type() === "warning") console.error("console", m.text().slice(0, 300)); });
  page.on("requestfailed", (r) => console.error("requestfailed", r.url(), r.failure()?.errorText));
  const loadStart = Date.now();
  const warm = process.argv.includes("--warm");
  await page.goto("http://127.0.0.1:" + server.address().port + (warm ? "/?warm=1" : "/"));
  await page.getByRole("button", { name: "Open agent" }).waitFor({ timeout: 90000 });
  console.log("First screen (ms)", Date.now() - loadStart);
  const openStart = Date.now();
  await page.getByRole("button", { name: "Open agent" }).click();
  const status = page.getByText(/^Agent /).filter({ visible: true }).first();
  await status.waitFor({ timeout: 90000 }).catch(async (error) => {
    await page.screenshot({ path: "/tmp/agent-stuck.png" });
    console.error("errors", errors);
    throw error;
  });
  console.log("Agent opened (ms after press)", Date.now() - openStart, warm ? "(warm)" : "");
  if (warm) await page.waitForTimeout(5000);
  // composer and plain hold free text with spaces: read them by position.
  const state = async () => {
    const text = await status.textContent();
    const head = text.slice(6, text.indexOf(" composer="));
    const fields = Object.fromEntries(head.split(" ").map((p) => [p.slice(0, p.indexOf("=")), p.slice(p.indexOf("=") + 1)]));
    fields.composer = /composer=(.*) plain=/s.exec(text)?.[1] ?? "";
    fields.plain = /plain=(.*)$/s.exec(text)?.[1] ?? "";
    return fields;
  };
  await page.evaluate(() => {
    window.frames_ = [];
    window.tasks = [];
    window.t0 = performance.now();
    new PerformanceObserver((l) => window.tasks.push(...l.getEntries().map((e) => [Math.round(e.startTime - window.t0), Math.round(e.duration)]))).observe({ type: "longtask" });
    let last;
    const tick = (now) => { if (last) window.frames_.push(now - last); last = now; window.raf = requestAnimationFrame(tick); };
    window.raf = requestAnimationFrame(tick);
  });
  const started = Date.now();
  await page.getByRole("button", { name: "Stream" }).click();
  for (;;) {
    const s = await state();
    if (s.done === "true") break;
    if (Date.now() - started > 180000) throw new Error("Stream did not finish: " + JSON.stringify(s));
    await page.waitForTimeout(250);
  }
  const elapsed = Date.now() - started;
  const { frames, tasks } = await page.evaluate(() => { cancelAnimationFrame(window.raf); return { frames: window.frames_, tasks: window.tasks }; });
  frames.sort((a, b) => a - b);
  const final = await state();
  const visibleText = await page.evaluate(() => document.body.innerText);
  const dom = await page.evaluate(() => document.querySelectorAll("*").length);
  // IME: compose "ni" then commit 你好 in the composer.
  await page.screenshot({ path: "/tmp/agent-final.png" });
  await page.getByText("Ask about your library").filter({ visible: true }).first().click();
  await page.keyboard.type("hi ");
  const cdp = await page.context().newCDPSession(page);
  await page.keyboard.insertText("你");
  await page.waitForTimeout(200);
  const plainInsert = (await state()).composer;
  await cdp.send("Input.imeSetComposition", { text: "n", selectionStart: 1, selectionEnd: 1 });
  await cdp.send("Input.imeSetComposition", { text: "ni", selectionStart: 2, selectionEnd: 2 });
  await page.waitForTimeout(200);
  const mid = (await state()).composer;
  await cdp.send("Input.insertText", { text: "好" });
  await page.waitForTimeout(300);
  const composed = (await state()).composer;
  const focus = await page.evaluate(() => { const el = document.activeElement; return el ? `${el.tagName}${el.isContentEditable ? "[editable]" : ""}` : "none"; });
  await page.getByLabel("Plain composer").click();
  await page.keyboard.type("hi ");
  await page.keyboard.insertText("你");
  await cdp.send("Input.imeSetComposition", { text: "ni", selectionStart: 2, selectionEnd: 2 });
  await cdp.send("Input.insertText", { text: "好" });
  await page.waitForTimeout(300);
  const plainComposer = (await state()).plain;
  const result = {
    chars: final.chars, elapsedMs: elapsed, frames: frames.length,
    p50: frames[Math.floor(frames.length / 2)], p95: frames[Math.ceil(frames.length * 0.95) - 1], max: frames.at(-1),
    longTasks: tasks.map(([at, ms]) => `${ms}ms@${at}`).join(" "), dom,
    cards: final.cards, rawCardSyntaxVisible: visibleText.includes("[[asset:"),
    rawTexVisible: visibleText.includes("\\int") || visibleText.includes("\\pi"),
    codeVisible: visibleText.includes("assets.filter"),
    plainComposer, plainInsert, imeMid: mid, imeCommitted: composed, focus, errors,
  };
  console.log(result);
  assert.equal(final.cards, "80");
  assert.ok(composed.startsWith("hi 你好|"), "IME text not committed to RichEditor");
  assert.equal(plainComposer, "hi 你好", "IME text not committed to Input");
  console.log("S12 agent probe done");
} finally {
  await browser.close();
  server.close();
}
