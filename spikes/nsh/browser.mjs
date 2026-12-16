// Run against an nsh web package, on loopback only.
import assert from "node:assert/strict";
import { serve } from "./static.mjs";
import { chromium } from "playwright";

const server = await serve(process.argv[2]);
const baseline = process.argv.includes("--baseline");
async function probe(browser, url) {
  const page = await browser.newPage({ viewport: { width: 1280, height: 800 } });
  const errors = [];
  page.on("pageerror", (error) => errors.push(error.message));
  page.on("console", (msg) => {
    if (msg.type() === "error") console.error(msg.text());
  });
  await page.goto(url, { waitUntil: "commit" });
  const visible = (text) => page.getByText(text, { exact: true }).filter({ visible: true }).first();
  await visible(baseline ? "Not pressed yet" : "0").waitFor({ timeout: 15000 });
  console.log("First visible label (ms)", await page.evaluate(() => performance.now()));
  if (baseline) {
    await visible("Press me").click();
    await visible("Pressed once").waitFor();
  } else {
    for (const [fraction, target] of [[0.5, "50000"], [1, "99999"], [0, "0"]]) {
      await page.getByRole("button", { name: "Jump " + fraction, exact: true }).click();
      await visible(target).waitFor({ timeout: 5000 });
      await page.waitForTimeout(2000);
      const box = await visible(target).boundingBox();
      assert.ok(box && box.y < 800 && box.y + box.height > 0, "Offscreen asset " + target);
      console.log("Jump", target, await page.evaluate(() => document.querySelectorAll("*").length));
    }
    const cdp = await page.context().newCDPSession(page);
    await page.evaluate(() => {
      window.framesMs = [];
      let previous;
      function sample(now) {
        if (previous) window.framesMs.push(now - previous);
        previous = now;
        window.sampleId = requestAnimationFrame(sample);
      }
      sample(performance.now());
    });
    await cdp.send("Input.synthesizeScrollGesture", {
      x: 620, y: 650, yDistance: -12000, speed: 4000, gestureSourceType: "mouse",
    });
    const times = await page.evaluate(() => {
      cancelAnimationFrame(window.sampleId);
      return window.framesMs.slice(1);
    });
    assert.ok(times.length > 1);
    times.sort((a, b) => a - b);
    await page.waitForTimeout(2000);
    const settled = await page.evaluate(() => {
      const labels = [...document.querySelectorAll("*")].filter((el) => {
        if (el.children.length || !/^\d+$/.test(el.textContent)) return false;
        const rect = el.getBoundingClientRect();
        return rect.width > 0 && rect.height > 0 && rect.bottom > 0 && rect.top < innerHeight &&
          !el.closest('[aria-hidden="true"]');
      });
      return { nodes: document.querySelectorAll("*").length, assets: labels.map((el) => el.textContent) };
    });
    console.log({ frames: times.length, p95: times[Math.ceil(times.length * 0.95) - 1], settled });
    assert.ok(settled.assets.length && !settled.assets.includes("0"), "Scroll did not settle on new tiles");
    // More flings, sampled as grid-web.mjs samples the frozen web/ grid.
    for (let n = 2; n <= Number(process.env.FLINGS ?? 1); n++) {
      await page.evaluate(() => {
        window.framesMs = [];
        let previous;
        const sample = (now) => {
          if (previous) window.framesMs.push(now - previous);
          previous = now;
          window.sampleId = requestAnimationFrame(sample);
        };
        window.sampleId = requestAnimationFrame(sample);
      });
      await cdp.send("Input.synthesizeScrollGesture", { x: 620, y: 650, yDistance: -12000, speed: 4000, gestureSourceType: "mouse" });
      const more = await page.evaluate(() => {
        cancelAnimationFrame(window.sampleId);
        return window.framesMs.slice(1);
      });
      more.sort((a, b) => a - b);
      await page.waitForTimeout(2000);
      const nodes = await page.evaluate(() => document.querySelectorAll("*").length);
      console.log(JSON.stringify({ fling: n, frames: more.length, p95: more[Math.ceil(more.length * 0.95) - 1], max: more.at(-1), nodes }));
    }
  }
  assert.deepEqual(errors, []);
}

const browser = await chromium.launch();
try {
  await new Promise((ready) => server.listen(0, "127.0.0.1", ready));
  await probe(browser, "http://127.0.0.1:" + server.address().port);
} finally {
  await browser.close();
  server.close();
}
