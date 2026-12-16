// S1 reference: the frozen web/ /assets grid over a synthetic 100,000-photo
// library. The real Server (the image's own web/ build) answers auth, setup
// and the shell; only the browse list, the timeline and thumbnails are faked.
// The same fling as browser.mjs runs repeatedly; frames and DOM nodes are
// sampled after each.
import { chromium } from "playwright";
import { launch } from "./server.mjs";

const total = 100_000;
const perMonth = 1000;
const flings = Number(process.env.FLINGS ?? 5);
const shapes = [[4032, 3024], [3024, 4032], [4000, 2250], [3000, 3000], [4032, 3024], [5472, 3648]];
const jpeg = Buffer.from(
  "/9j/2wCEAAYEBQYFBAYGBQYHBwYIChAKCgkJChQODwwQFxQYGBcUFhYaHSUfGhsjHBYWICwgIyYnKSopGR8tMC0oMCUoKSgBBwcHCggKEwoKEygaFhooKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKP/AABEIACAAIAMBIgACEQEDEQH/xAGiAAABBQEBAQEBAQAAAAAAAAAAAQIDBAUGBwgJCgsQAAIBAwMCBAMFBQQEAAABfQECAwAEEQUSITFBBhNRYQcicRQygZGhCCNCscEVUtHwJDNicoIJChYXGBkaJSYnKCkqNDU2Nzg5OkNERUZHSElKU1RVVldYWVpjZGVmZ2hpanN0dXZ3eHl6g4SFhoeIiYqSk5SVlpeYmZqio6Slpqeoqaqys7S1tre4ubrCw8TFxsfIycrS09TV1tfY2drh4uPk5ebn6Onq8fLz9PX29/j5+gEAAwEBAQEBAQEBAQAAAAAAAAECAwQFBgcICQoLEQACAQIEBAMEBwUEBAABAncAAQIDEQQFITEGEkFRB2FxEyIygQgUQpGhscEJIzNS8BVictEKFiQ04SXxFxgZGiYnKCkqNTY3ODk6Q0RFRkdISUpTVFVWV1hZWmNkZWZnaGlqc3R1dnd4eXqCg4SFhoeIiYqSk5SVlpeYmZqio6Slpqeoqaqys7S1tre4ubrCw8TFxsfIycrS09TV1tfY2dri4+Tl5ufo6ery8/T19vf4+fr/2gAMAwEAAhEDEQA/APDrTTuny1s2mndOK2bTTunFbNpp3T5a+5r47zObKsy21Me007p8tbNpp3T5a2bTTuny1s2mndOK8evjvM/ScqzLbUxbTTunFbNpp3T5a2bTTuny1tWmndPlrx6+O8z+ecqzHbUxrTTuny1s2mndOK2bTTunFbVpp3TivGr47zP0nKsx21P/2Q==",
  "base64",
);

const uuid = (i) => `00000000-0000-4000-8000-${String(i + 1).padStart(12, "0")}`;
function month(m) {
  // m = 0 is 2026-11, counting back one month per thousand photos.
  const d = new Date(Date.UTC(2026, 10 - m, 1));
  return { key: d.toISOString().slice(0, 7), start: d.getTime() };
}
function item(i) {
  const m = month(Math.floor(i / perMonth));
  const within = i % perMonth;
  // Newest first inside the month: day 28 down to day 1.
  const taken = new Date(m.start + (27 - Math.floor((within * 27) / perMonth)) * 86400000 + 43200000 - within * 1000);
  const [width, height] = shapes[i % shapes.length];
  const id = uuid(i);
  return {
    type: "media_item",
    id: "media:" + id,
    media_item: {
      media_item_id: id,
      media_kind: "photo",
      primary_asset: {
        asset_id: id, type: "PHOTO", original_filename: `IMG_${String(i).padStart(6, "0")}.jpg`,
        width, height, taken_time: taken.toISOString(), capture_offset_minutes: 0,
      },
    },
  };
}
const buckets = Array.from({ length: total / perMonth }, (_, m) => ({ month: month(m).key, count: perMonth, offset: m * perMonth }));

const browser = await chromium.launch();
const server = await launch(null);
try {
  await server.bootstrap("probe-admin", "Lumilio-E2E-2026!");
  const context = await browser.newContext({ viewport: { width: 1280, height: 800 }, locale: "en-US" });
  const page = await context.newPage();
  const errors = [];
  page.on("pageerror", (error) => errors.push(error.message));
  let listCalls = 0;
  await page.route("**/api/v1/assets/list", async (route) => {
    const body = route.request().postDataJSON();
    const offset = body.pagination?.offset ?? 0;
    const limit = body.pagination?.limit ?? 50;
    listCalls++;
    const items = Array.from({ length: Math.max(0, Math.min(limit, total - offset)) }, (_, k) => item(offset + k));
    await route.fulfill({ json: { items, total_visible: total, limit, offset } });
  });
  await page.route("**/api/v1/assets/timeline", (route) => route.fulfill({ json: { total_visible: total, buckets } }));
  await page.route("**/api/v1/assets/*/thumbnail*", (route) => route.fulfill({ body: jpeg, contentType: "image/jpeg" }));

  // The frozen LoginPage steps.
  await page.goto(server.origin + "/login");
  await page.getByLabel("Username", { exact: true }).fill("probe-admin");
  await page.getByRole("button", { name: "Continue" }).click();
  await page.getByLabel("Password", { exact: true }).fill("Lumilio-E2E-2026!");
  await page.getByRole("button", { name: "Sign in" }).click();
  await page.waitForURL(/\/$/);

  const begin = Date.now();
  await page.goto(server.origin + "/assets");
  await page.locator("[role=listitem][data-asset-id]").first().waitFor({ timeout: 30000 });
  console.log("First tile visible (ms)", Date.now() - begin);
  const wall = await page.locator("[data-testid=asset-wall]").boundingBox();
  const cdp = await context.newCDPSession(page);
  const rows = [];
  for (let n = 1; n <= flings; n++) {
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
    await cdp.send("Input.synthesizeScrollGesture", {
      x: Math.round(wall.x + wall.width / 2), y: Math.round(wall.y + wall.height - 150),
      yDistance: -12000, speed: 4000, gestureSourceType: "mouse",
    });
    const times = await page.evaluate(() => {
      cancelAnimationFrame(window.sampleId);
      return window.framesMs.slice(1);
    });
    times.sort((a, b) => a - b);
    await page.waitForTimeout(2000);
    const settled = await page.evaluate(() => {
      const tiles = [...document.querySelectorAll("[role=listitem][data-asset-id]")].filter((el) => {
        const r = el.getBoundingClientRect();
        return r.bottom > 0 && r.top < innerHeight && r.width > 0;
      });
      const blank = tiles.filter((el) => {
        const img = el.querySelector("img");
        return !img || !img.complete || img.naturalWidth === 0;
      }).length;
      return { nodes: document.querySelectorAll("*").length, tilesMounted: document.querySelectorAll("[role=listitem][data-asset-id]").length, visible: tiles.length, blank };
    });
    rows.push({ fling: n, frames: times.length, p95: times[Math.ceil(times.length * 0.95) - 1], max: times.at(-1), ...settled, listCalls });
    console.log(JSON.stringify(rows.at(-1)));
  }
  console.log({ errors: errors.slice(0, 5) });
} finally {
  await browser.close();
  await server.dispose();
}
