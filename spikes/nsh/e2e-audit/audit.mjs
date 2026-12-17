// Layer 3 Playwright Light + Dark automated DOM geometry, contrast,
// overlay overflow, control state, pagination scroll, Map/route remount,
// and side-by-side visual audit across web/ and frontend/ (Phase 0).
//
// Usage (on radxa-x4 from spikes/nsh/):
//   node e2e-audit/audit.mjs [--nsh-bundle ../../frontend/.nsh/out/"Lumilio Photos"] [--gallery-bundle ../../frontend/packages/ui/gallery/.nsh/out/"Lumilio UI Gallery"] [--out /tmp/lumilio-audit]
import { mkdir, writeFile } from "node:fs/promises";
import { join, resolve } from "node:path";
import { chromium } from "playwright";
import { launch } from "../server.mjs";
import { serve } from "../static.mjs";

function arg(name, fallback) {
  const i = process.argv.indexOf(name);
  return i >= 0 && i + 1 < process.argv.length ? process.argv[i + 1] : fallback;
}

const NSH_BUNDLE = arg("--nsh-bundle", resolve("../../frontend/.nsh/out/Lumilio Photos"));
const GALLERY_BUNDLE = arg("--gallery-bundle", resolve("../../frontend/packages/ui/gallery/.nsh/out/lumilio-ui gallery"));
const OUT_DIR = arg("--out", "/tmp/lumilio-audit");
const CHROME_PATH = process.env.CHROME_PATH ?? "/home/compute/.cache/ms-playwright/chromium-1255/chrome-linux64/chrome";

function rational(degrees) {
  const abs = Math.abs(degrees);
  const d = Math.floor(abs);
  const minutes = (abs - d) * 60;
  const m = Math.floor(minutes);
  const s = Math.round((minutes - m) * 60 * 100);
  const out = Buffer.alloc(24);
  [d, 1, m, 1, s, 100].forEach((value, index) => out.writeUInt32BE(value, index * 4));
  return out;
}

function withExif(jpeg, facts) {
  const tiff = Buffer.alloc(190);
  tiff.write("MM", 0, "latin1");
  tiff.writeUInt16BE(42, 2);
  tiff.writeUInt32BE(8, 4);
  const entry = (at, tag, type, count, value) => {
    tiff.writeUInt16BE(tag, at);
    tiff.writeUInt16BE(type, at + 2);
    tiff.writeUInt32BE(count, at + 4);
    if (typeof value === "number") tiff.writeUInt32BE(value, at + 8);
    else value.copy(tiff, at + 8);
  };
  tiff.writeUInt16BE(2, 8);
  entry(10, 0x8769, 4, 1, 38);
  entry(22, 0x8825, 4, 1, 76);
  tiff.writeUInt32BE(0, 34);
  tiff.writeUInt16BE(1, 38);
  entry(40, 0x9003, 2, 20, 56);
  tiff.writeUInt32BE(0, 52);
  tiff.write(`${facts.taken}\0`, 56, "latin1");
  tiff.writeUInt16BE(5, 76);
  entry(78, 0x0000, 1, 4, Buffer.from([2, 3, 0, 0]));
  entry(90, 0x0001, 2, 2, Buffer.from(facts.latitude >= 0 ? "N\0\0\0" : "S\0\0\0", "latin1"));
  entry(102, 0x0002, 5, 3, 142);
  entry(114, 0x0003, 2, 2, Buffer.from(facts.longitude >= 0 ? "E\0\0\0" : "W\0\0\0", "latin1"));
  entry(126, 0x0004, 5, 3, 166);
  tiff.writeUInt32BE(0, 138);
  rational(facts.latitude).copy(tiff, 142);
  rational(facts.longitude).copy(tiff, 166);
  const header = Buffer.from("Exif\0\0", "latin1");
  const length = Buffer.alloc(2);
  length.writeUInt16BE(2 + header.length + tiff.length);
  return Buffer.concat([jpeg.subarray(0, 2), Buffer.from([0xff, 0xe1]), length, header, tiff, jpeg.subarray(2)]);
}

async function seedServer(server, browser) {
  const { token } = await server.bootstrap("probe-admin", "Lumilio-E2E-2026!");
  const auth = { authorization: `Bearer ${token}` };

  const painter = await browser.newPage({ viewport: { width: 320, height: 240 } });
  const colors = ["#b85d43", "#2b5b84", "#3d7a5a", "#6e5a8c", "#9c7a3b", "#456b78"];
  const assetIds = [];

  // Upload 3 GPS photos + 53 timeline photos across 2008..2026 (56 total -> triggers pagination + multi-year TimeJump).
  const gpsShots = [
    { name: "kyoto-a.jpg", colour: "#c0392b", lat: 35.0116, lng: 135.7681, taken: "2025:04:01 10:00:00" },
    { name: "kyoto-b.jpg", colour: "#2471a3", lat: 35.0127, lng: 135.7702, taken: "2025:04:01 11:00:00" },
    { name: "lisbon.jpg", colour: "#229954", lat: 38.7223, lng: -9.1393, taken: "2025:05:10 14:00:00" },
  ];

  for (const shot of gpsShots) {
    await painter.setContent(`<body style="margin:0;background:${shot.colour}"></body>`);
    const raw = await painter.screenshot({ type: "jpeg", quality: 85 });
    const jpeg = withExif(raw, { taken: shot.taken, latitude: shot.lat, longitude: shot.lng });
    const form = new FormData();
    form.append("file", new Blob([jpeg], { type: "image/jpeg" }), shot.name);
    const res = await fetch(`${server.origin}/api/v1/assets`, { method: "POST", headers: auth, body: form });
    const body = await res.json();
    if (body?.asset_id) assetIds.push(body.asset_id);
  }

  for (let i = 0; i < 53; i++) {
    const year = 2026 - (i % 19); // 2026 down to 2008
    const month = String((i % 12) + 1).padStart(2, "0");
    const day = String((i % 25) + 1).padStart(2, "0");
    const colour = colors[i % colors.length];
    await painter.setContent(`<body style="margin:0;background:${colour};display:flex;align-items:center;justify-content:center;color:#fff;font:bold 32px sans-serif">${year}-${month}</body>`);
    const raw = await painter.screenshot({ type: "jpeg", quality: 80 });
    const jpeg = withExif(raw, { taken: `${year}:${month}:${day} 12:00:00`, latitude: 35.0, lng: 135.7, longitude: 135.7 });
    const form = new FormData();
    form.append("file", new Blob([jpeg], { type: "image/jpeg" }), `seed-${String(i).padStart(2, "0")}-${year}.jpg`);
    const res = await fetch(`${server.origin}/api/v1/assets`, { method: "POST", headers: auth, body: form });
    const body = await res.json();
    if (body?.asset_id) assetIds.push(body.asset_id);
  }
  await painter.close();

  // Wait until at least 55 assets are visible in /assets/list and map-points has GPS assets.
  const deadline = Date.now() + 90_000;
  let listedIds = [];
  while (Date.now() < deadline) {
    const listRes = await server.api("/api/v1/assets/list", {
      method: "POST",
      body: JSON.stringify({ pagination: { limit: 60, offset: 0 }, filter: {}, stack_mode: "collapsed" }),
    }, token);
    listedIds = (listRes.items ?? [])
      .map((item) => item?.media_item?.primary_asset?.asset_id ?? item?.stack?.cover?.primary_asset?.asset_id)
      .filter(Boolean);
    const mp = await server.api("/api/v1/assets/map-points?limit=100&west=-180&south=-90&east=180&north=90", {}, token);
    if (listedIds.length >= 55 && (mp.points?.length ?? 0) >= 3) break;
    await new Promise((r) => setTimeout(r, 1000));
  }

  // Create an album with 2 photos, a share link, and trash 1 photo.
  const albumRes = await server.api("/api/v1/albums", {
    method: "POST",
    body: JSON.stringify({ album_name: "Summer Trip 2026", description: "Audit album with multi-line description\nto test header alignment." }),
  }, token);
  const albumId = albumRes.album_id ?? albumRes.album?.album_id;
  if (albumId && listedIds.length >= 2) {
    for (const id of listedIds.slice(0, 2)) {
      await server.api(`/api/v1/albums/${albumId}/assets/${id}`, { method: "POST", body: JSON.stringify({}) }, token).catch(() => {});
    }
  }
  let shareToken = null;
  if (albumId) {
    const shareRes = await server.api("/api/v1/share-links", {
      method: "POST",
      body: JSON.stringify({ source_kind: "album", source_ref: String(albumId), title: "Shared Album" }),
    }, token).catch(() => null);
    shareToken = shareRes?.token ?? shareRes?.share_url?.split("/s/")?.[1] ?? null;
    if (!shareToken) {
      const shares = await server.api("/api/v1/share-links", {}, token).catch(() => null);
      shareToken = shares?.items?.[0]?.token ?? null;
    }
  }
  if (listedIds.length >= 3) {
    await server.api("/api/v1/assets/trash", {
      method: "POST",
      body: JSON.stringify({ asset_ids: [listedIds[listedIds.length - 1]] }),
    }, token).catch(() => {});
  }

  const eventsRes = await server.api("/api/v1/events?limit=10&offset=0", {}, token).catch(() => null);
  const eventId = eventsRes?.events?.[0]?.event_id ?? null;

  return { token, albumId, shareToken, eventId, assetCount: listedIds.length };
}

async function runDomAudit(page, scheme) {
  return await page.evaluate((currentScheme) => {
    function parseRgb(str) {
      if (!str || str === "transparent") return null;
      const m = str.match(/rgba?\(([^)]+)\)/);
      if (m) {
        const parts = m[1].split(/[\s,/]+/).filter(Boolean).map(Number);
        return { r: parts[0], g: parts[1], b: parts[2], a: parts[3] ?? 1 };
      }
      // Handle oklch or other modern color by drawing onto a 1x1 canvas
      const c = document.createElement("canvas");
      c.width = 1;
      c.height = 1;
      const ctx = c.getContext("2d");
      ctx.fillStyle = str;
      ctx.fillRect(0, 0, 1, 1);
      const d = ctx.getImageData(0, 0, 1, 1).data;
      return { r: d[0], g: d[1], b: d[2], a: d[3] / 255 };
    }
    function relLum(rgb) {
      const f = (v) => {
        const s = v / 255;
        return s <= 0.03928 ? s / 12.92 : Math.pow((s + 0.055) / 1.055, 2.4);
      };
      return 0.2126 * f(rgb.r) + 0.7152 * f(rgb.g) + 0.0722 * f(rgb.b);
    }
    function contrast(a, b) {
      const la = relLum(a);
      const lb = relLum(b);
      return (Math.max(la, lb) + 0.05) / (Math.min(la, lb) + 0.05);
    }
    function effectiveBg(el) {
      let cur = el;
      while (cur && cur.nodeType === 1) {
        const bg = parseRgb(getComputedStyle(cur).backgroundColor);
        if (bg && bg.a >= 0.85) return bg;
        cur = cur.parentElement;
      }
      const rootBg = parseRgb(getComputedStyle(document.body).backgroundColor);
      if (rootBg && rootBg.a >= 0.85) return rootBg;
      return currentScheme === "dark" ? { r: 24, g: 24, b: 24, a: 1 } : { r: 252, g: 252, b: 252, a: 1 };
    }
    function isVisible(el) {
      const rect = el.getBoundingClientRect();
      if (rect.width <= 0 || rect.height <= 0) return false;
      if (rect.bottom < 0 || rect.right < 0 || rect.top > window.innerHeight || rect.left > window.innerWidth) return false;
      const st = getComputedStyle(el);
      if (st.visibility === "hidden" || st.display === "none" || Number(st.opacity) === 0) return false;
      return true;
    }

    const contrastIssues = [];
    const iconIssues = [];
    const inputIssues = [];

    // 1. Check inputs & textareas
    for (const el of document.querySelectorAll("input, textarea")) {
      if (!isVisible(el)) continue;
      const st = getComputedStyle(el);
      const fg = parseRgb(st.color);
      const bg = effectiveBg(el);
      if (fg && bg) {
        const cr = contrast(fg, bg);
        if (cr < 3.0) {
          inputIssues.push({
            tag: el.tagName.toLowerCase(),
            ariaLabel: el.getAttribute("aria-label") || el.getAttribute("placeholder") || "",
            color: st.color,
            bg: `rgb(${bg.r},${bg.g},${bg.b})`,
            contrast: Number(cr.toFixed(2)),
          });
        }
      }
    }

    // 2. Check visible text elements (leaf text nodes)
    const seen = new Set();
    const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
    let node;
    while ((node = walker.nextNode())) {
      if (!node.nodeValue || !node.nodeValue.trim()) continue;
      const el = node.parentElement;
      if (!el || seen.has(el) || !isVisible(el)) continue;
      if (el.closest('[aria-hidden="true"]')) continue;
      seen.add(el);
      const st = getComputedStyle(el);
      const fg = parseRgb(st.color);
      const bg = effectiveBg(el);
      if (fg && bg) {
        const cr = contrast(fg, bg);
        if (cr < 2.8) {
          contrastIssues.push({
            text: el.textContent.trim().slice(0, 40),
            color: st.color,
            bg: `rgb(${bg.r},${bg.g},${bg.b})`,
            contrast: Number(cr.toFixed(2)),
          });
        }
      }
    }

    // 3. Check tinted SVG/data-URI icons (tint-current or SVG img)
    for (const img of document.querySelectorAll('img[src^="data:image/svg+xml"], [style*="mask-image"], [style*="-webkit-mask-image"]')) {
      if (!isVisible(img)) continue;
      const st = getComputedStyle(img);
      const bg = effectiveBg(img);
      const tint = parseRgb(st.backgroundColor) || parseRgb(st.color);
      const mask = st.webkitMaskImage || st.maskImage || "";
      if (currentScheme === "dark" && mask && mask !== "none") {
        // nsh renders tint-current via mask-image + backgroundColor or color
        if (tint && relLum(tint) < 0.08 && relLum(bg) < 0.15) {
          iconIssues.push({
            kind: "dark-masked-icon",
            label: img.getAttribute("aria-label") || img.parentElement?.getAttribute("aria-label") || "",
            color: st.color,
            bgColor: st.backgroundColor,
            ancestorBg: `rgb(${bg.r},${bg.g},${bg.b})`,
          });
        }
      } else if (currentScheme === "dark" && img.tagName === "IMG" && (img.getAttribute("src") || "").includes("fill%3D%22%23000")) {
        // Un-tinted black SVG data URI in dark mode!
        if (st.filter === "none" && (!mask || mask === "none") && relLum(bg) < 0.15) {
          iconIssues.push({
            kind: "untinted-black-svg-img",
            label: img.getAttribute("aria-label") || img.parentElement?.getAttribute("aria-label") || "",
            color: st.color,
            filter: st.filter,
            ancestorBg: `rgb(${bg.r},${bg.g},${bg.b})`,
          });
        }
      }
    }

    // 4. Check progressbars
    const progressBars = [];
    for (const pb of document.querySelectorAll('[role="progressbar"]')) {
      if (!isVisible(pb)) continue;
      const rect = pb.getBoundingClientRect();
      const child = pb.firstElementChild;
      const childRect = child ? child.getBoundingClientRect() : null;
      progressBars.push({
        label: pb.getAttribute("aria-label") || "",
        valuenow: pb.getAttribute("aria-valuenow"),
        valuemax: pb.getAttribute("aria-valuemax"),
        trackWidth: Math.round(rect.width),
        fillWidth: childRect ? Math.round(childRect.width) : null,
        fillRatio: childRect && rect.width > 0 ? Number((childRect.width / rect.width).toFixed(4)) : null,
      });
    }

    // 5. Check horizontal toolbar/header control height/center alignment
    const toolbarMisalignments = [];
    const headerRow = document.querySelector("main header, [role='banner'] + div [role='heading'], h1")?.parentElement?.parentElement;
    if (headerRow) {
      const controls = [...headerRow.querySelectorAll('button, [role="button"], [role="combobox"], [role="radiogroup"], input')]
        .filter((c) => isVisible(c))
        .map((c) => {
          const r = c.getBoundingClientRect();
          return { label: c.getAttribute("aria-label") || c.textContent?.trim().slice(0, 20) || c.tagName, h: Math.round(r.height), cy: Math.round(r.top + r.height / 2), top: Math.round(r.top) };
        });
      if (controls.length >= 2) {
        const heights = new Set(controls.map((c) => c.h));
        const maxCy = Math.max(...controls.map((c) => c.cy));
        const minCy = Math.min(...controls.map((c) => c.cy));
        if (heights.size > 1 || maxCy - minCy > 3) {
          toolbarMisalignments.push({ heightSpread: [...heights], centerDeltaPx: maxCy - minCy, controls });
        }
      }
    }

    return {
      inputIssues,
      contrastIssues: contrastIssues.slice(0, 15),
      contrastIssueCount: contrastIssues.length,
      iconIssues,
      progressBars,
      toolbarMisalignments,
    };
  }, scheme);
}

async function checkOverlayOverflow(page, containerSelector) {
  return await page.evaluate((sel) => {
    const root = document.querySelector(sel);
    if (!root) return { found: false };
    const rootRect = root.getBoundingClientRect();
    const overflows = [];
    for (const el of root.querySelectorAll("*")) {
      const r = el.getBoundingClientRect();
      if (r.width <= 0 || r.height <= 0) continue;
      // Check if an ancestor inside root scrolls
      let cur = el.parentElement;
      let scrollOwner = null;
      while (cur && cur !== root.parentElement) {
        const st = getComputedStyle(cur);
        if ((st.overflowY === "auto" || st.overflowY === "scroll") && cur.scrollHeight > cur.clientHeight + 2) {
          scrollOwner = cur;
          break;
        }
        cur = cur.parentElement;
      }
      if (scrollOwner) {
        const sr = scrollOwner.getBoundingClientRect();
        if (sr.bottom > rootRect.bottom + 4) {
          overflows.push({ kind: "scroll-owner-exceeds-popup", ownerBottom: Math.round(sr.bottom), popupBottom: Math.round(rootRect.bottom) });
        }
        continue;
      }
      if (r.bottom > rootRect.bottom + 3 || r.right > rootRect.right + 3) {
        overflows.push({
          tag: el.tagName.toLowerCase(),
          text: (el.textContent || "").trim().slice(0, 30),
          childBottom: Math.round(r.bottom),
          popupBottom: Math.round(rootRect.bottom),
          overflowPx: Math.round(r.bottom - rootRect.bottom),
        });
      }
    }
    return {
      found: true,
      popupBox: { w: Math.round(rootRect.width), h: Math.round(rootRect.height), top: Math.round(rootRect.top), bottom: Math.round(rootRect.bottom) },
      overflowCount: overflows.length,
      overflowSample: overflows.slice(0, 8),
    };
  }, containerSelector);
}

async function auditTarget(kind, origin, seed, browser, outDir) {
  const report = { kind, themes: {}, specialChecks: {} };

  for (const scheme of ["light", "dark"]) {
    const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, colorScheme: scheme });
    const page = await context.newPage();
    const pageErrors = [];
    page.on("pageerror", (e) => pageErrors.push(e.message));
    const themeReport = { routes: {}, overlays: {}, pageErrors };

    // 1. /login (signed-out)
    await page.goto(`${origin}/login`, { waitUntil: "networkidle" }).catch(() => {});
    await page.getByRole("textbox", { name: "Username" }).waitFor({ timeout: 15_000 }).catch(() => {});
    await page.waitForTimeout(300);
    themeReport.routes["/login"] = await runDomAudit(page, scheme);
    await page.screenshot({ path: join(outDir, `${kind}-${scheme}-login.png`) });

    // Sign in
    await page.getByRole("textbox", { name: "Username" }).fill("probe-admin");
    await page.getByRole("button", { name: "Continue" }).click();
    await page.getByRole("textbox", { name: "Password" }).waitFor({ timeout: 10_000 });
    await page.waitForTimeout(200);
    themeReport.routes["/login-password"] = await runDomAudit(page, scheme);
    await page.screenshot({ path: join(outDir, `${kind}-${scheme}-login-pw.png`) });

    await page.getByRole("textbox", { name: "Password" }).fill("Lumilio-E2E-2026!");
    await page.getByRole("button", { name: "Sign in" }).click();
    await page.waitForURL(/\/$/, { timeout: 15_000 });
    await page.waitForTimeout(800);

    // 2. Core routes
    const routes = [
      ["assets", "/assets"],
      ["albums", "/collections/albums"],
      ...(seed.albumId ? [["album-detail", `/collections/${seed.albumId}`]] : []),
      ["events", "/collections/events"],
      ...(seed.eventId ? [["event-detail", `/collections/events/${seed.eventId}`]] : []),
      ["places", "/collections/places"],
      ["map", "/collections/map"],
      ["people", "/people"],
      ["music", "/music"],
      ["lumen", "/lumen"],
      ["utilities", "/collections/utilities"],
      ["trash", "/collections/trash"],
      ["settings-appearance", "/settings/appearance"],
      ["settings-storage", "/settings/storage"],
      ["settings-processing", "/settings/processing"],
      ["studio", "/studio"],
    ];

    for (const [slug, routePath] of routes) {
      await page.goto(`${origin}${routePath}`, { waitUntil: "domcontentloaded" });
      await page.waitForTimeout(900);
      themeReport.routes[slug] = await runDomAudit(page, scheme);
      await page.screenshot({ path: join(outDir, `${kind}-${scheme}-${slug}.png`) });
    }

    // 3. Overlays on /assets
    await page.goto(`${origin}/assets`, { waitUntil: "domcontentloaded" });
    await page.waitForTimeout(800);

    // TimeJumpControl popover
    const tjBtn = page.getByRole("button", { name: /Jump to month/i }).first();
    if (await tjBtn.isVisible().catch(() => false)) {
      await tjBtn.click();
      await page.waitForTimeout(400);
      const tjSel = '[data-testid="time-jump-matrix"], [role="dialog"]';
      themeReport.overlays.timeJump = await checkOverlayOverflow(page, tjSel);
      await page.screenshot({ path: join(outDir, `${kind}-${scheme}-overlay-timejump.png`) });
      await page.keyboard.press("Escape");
      await page.waitForTimeout(200);
    }

    // FilterTool popover
    const filterBtn = page.getByRole("button", { name: /Filters/i }).first();
    if (await filterBtn.isVisible().catch(() => false)) {
      await filterBtn.click();
      await page.waitForTimeout(400);
      const fSel = '[data-testid="filter-tool"], [role="dialog"]';
      themeReport.overlays.filterTool = await checkOverlayOverflow(page, fSel);
      await page.screenshot({ path: join(outDir, `${kind}-${scheme}-overlay-filter.png`) });
      await page.keyboard.press("Escape");
      await page.waitForTimeout(200);
    }

    // AddToAlbum dialog (enter Select mode -> pick first photo -> Actions -> Add to Album)
    try {
      const selectBtn = page.getByRole("button", { name: /^Select$/i }).first();
      if (await selectBtn.isVisible().catch(() => false)) {
        await selectBtn.click();
        await page.waitForTimeout(200);
        await page.getByRole("button", { name: /^Photo:/i }).first().click();
        await page.waitForTimeout(200);
        await page.getByRole("button", { name: /^Actions$/i }).first().click();
        await page.waitForTimeout(200);
        await page.getByRole("menuitem", { name: /Add to Album/i }).first().click();
        await page.waitForTimeout(400);
        themeReport.overlays.addToAlbum = await checkOverlayOverflow(page, '[role="dialog"]');
        themeReport.overlays.addToAlbumDom = await runDomAudit(page, scheme);
        await page.screenshot({ path: join(outDir, `${kind}-${scheme}-overlay-add-album.png`) });
        await page.keyboard.press("Escape");
        await page.waitForTimeout(200);
      }
    } catch {}

    // AssetViewer + Info panel
    try {
      await page.goto(`${origin}/assets`, { waitUntil: "domcontentloaded" });
      await page.waitForTimeout(700);
      await page.getByRole("button", { name: /^Photo:/i }).first().click();
      await page.waitForTimeout(500);
      const infoBtn = page.getByRole("button", { name: /Toggle asset information/i }).first();
      if (await infoBtn.isVisible().catch(() => false)) {
        await infoBtn.click();
        await page.waitForTimeout(400);
      }
      themeReport.routes["viewer"] = await runDomAudit(page, scheme);
      await page.screenshot({ path: join(outDir, `${kind}-${scheme}-viewer.png`) });
      await page.keyboard.press("Escape");
      await page.waitForTimeout(200);
    } catch {}

    // Storage Details & ScanHistory dialogs
    await page.goto(`${origin}/settings/storage`, { waitUntil: "domcontentloaded" });
    await page.waitForTimeout(800);
    try {
      const repoActions = page.locator('[data-testid^="repository-row-"]').first().getByRole("button", { name: /^Actions for /i }).first();
      if (await repoActions.isVisible().catch(() => false)) {
        await repoActions.click();
        await page.waitForTimeout(200);
        await page.getByRole("menuitem", { name: "Details" }).first().click({ timeout: 5000 });
        await page.waitForTimeout(300);
        themeReport.overlays.storageDetails = await checkOverlayOverflow(page, '[role="dialog"]');
        themeReport.overlays.storageDetailsDom = await runDomAudit(page, scheme);
        await page.screenshot({ path: join(outDir, `${kind}-${scheme}-overlay-storage-details.png`) });
        await page.keyboard.press("Escape");
        await page.waitForTimeout(200);

        await repoActions.click();
        await page.waitForTimeout(200);
        await page.getByRole("menuitem", { name: "Scan history" }).first().click({ timeout: 5000 });
        await page.waitForTimeout(300);
        themeReport.overlays.scanHistory = await checkOverlayOverflow(page, '[role="dialog"]');
        await page.screenshot({ path: join(outDir, `${kind}-${scheme}-overlay-scan-history.png`) });
        await page.keyboard.press("Escape");
        await page.waitForTimeout(200);
      }
    } catch {}

    // 4. Narrow viewport check on /assets & /settings/storage
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(`${origin}/assets`, { waitUntil: "domcontentloaded" });
    await page.waitForTimeout(600);
    themeReport.routes["narrow-assets"] = await runDomAudit(page, scheme);
    await page.screenshot({ path: join(outDir, `${kind}-${scheme}-narrow-assets.png`) });

    if (seed.shareToken) {
      await page.setViewportSize({ width: 1440, height: 900 });
      await page.goto(`${origin}/s/${seed.shareToken}`, { waitUntil: "domcontentloaded" });
      await page.waitForTimeout(600);
      themeReport.routes["public-share"] = await runDomAudit(page, scheme);
      await page.screenshot({ path: join(outDir, `${kind}-${scheme}-share.png`) });
    }

    report.themes[scheme] = themeReport;
    await context.close();
  }

  // 5. Special behavioural checks (light mode, 1440x900)
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, colorScheme: "light" });
  const p = await ctx.newPage();
  let healthRequests = 0;
  let clusterRequests = 0;
  let assetsListRequests = 0;
  p.on("request", (req) => {
    const u = req.url();
    if (u.includes("/api/v1/health")) healthRequests++;
    if (u.includes("/api/v1/locations/clusters")) clusterRequests++;
    if (u.includes("/api/v1/assets/list")) assetsListRequests++;
  });

  await p.goto(`${origin}/login`, { waitUntil: "networkidle" });
  await p.getByRole("textbox", { name: "Username" }).fill("probe-admin");
  await p.getByRole("button", { name: "Continue" }).click();
  await p.getByRole("textbox", { name: "Password" }).fill("Lumilio-E2E-2026!");
  await p.getByRole("button", { name: "Sign in" }).click();
  await p.waitForURL(/\/$/, { timeout: 15_000 });
  await p.waitForTimeout(1000);

  // Check infinite scroll scrollTop preservation on /assets
  const wallList = p.locator('[data-testid="assets-wall"]');
  const beforeScroll = await p.evaluate(() => {
    const el = document.querySelector('[data-testid="assets-wall"]');
    const scroller = el?.querySelector('[style*="overflow"]') || el;
    return { listFound: Boolean(el), scrollHeight: scroller?.scrollHeight ?? 0, clientHeight: scroller?.clientHeight ?? 0 };
  });
  const listCallsBefore = assetsListRequests;
  await p.evaluate(() => {
    const el = document.querySelector('[data-testid="assets-wall"]');
    const candidates = el ? [el, ...el.querySelectorAll("*")] : [];
    const scroller = candidates.find((c) => c.scrollHeight > c.clientHeight + 20) || el;
    if (scroller) scroller.scrollTop = scroller.scrollHeight;
  });
  await p.waitForTimeout(1500);
  const afterScroll = await p.evaluate(() => {
    const el = document.querySelector('[data-testid="assets-wall"]');
    const candidates = el ? [el, ...el.querySelectorAll("*")] : [];
    const scroller = candidates.find((c) => c.scrollHeight > c.clientHeight + 20) || el;
    return { scrollTop: scroller?.scrollTop ?? -1, scrollHeight: scroller?.scrollHeight ?? 0 };
  });
  report.specialChecks.infiniteScroll = {
    beforeScroll,
    afterScroll,
    listCallsBefore,
    listCallsAfter: assetsListRequests,
    preservedNonZeroScroll: afterScroll.scrollTop > 0,
  };

  // Check route navigation healthCalls (Shell/SystemStatusLine remount check)
  const healthBeforeNav = healthRequests;
  const nav = p.getByRole("navigation", { name: "Main" });
  await nav.getByRole("link", { name: "People", exact: true }).first().click();
  await p.waitForTimeout(500);
  await nav.getByRole("link", { name: "Places", exact: true }).first().click();
  await p.waitForTimeout(500);
  await nav.getByRole("link", { name: "Map", exact: true }).first().click();
  await p.waitForTimeout(1500);
  report.specialChecks.routeNav = {
    healthBeforeNav,
    healthAfterNav: healthRequests,
    healthDelta: healthRequests - healthBeforeNav,
  };

  // Check Map zoom WebView remount & /locations/clusters re-fetch
  const clusterBeforeZoom = clusterRequests;
  await p.evaluate(() => {
    window.__initialMapIframe = document.querySelector("iframe");
  });
  const zoomInBtn = p.getByRole("button", { name: /Zoom in/i }).first();
  if (await zoomInBtn.isVisible().catch(() => false)) {
    await zoomInBtn.click();
    await p.waitForTimeout(1500);
  }
  const mapZoomState = await p.evaluate(() => ({
    url: location.href,
    sameIframeNode: window.__initialMapIframe !== null && window.__initialMapIframe === document.querySelector("iframe"),
  }));
  report.specialChecks.mapZoom = {
    clusterBeforeZoom,
    clusterAfterZoom: clusterRequests,
    clusterDelta: clusterRequests - clusterBeforeZoom,
    ...mapZoomState,
  };

  await ctx.close();
  return report;
}

async function auditGallery(browser, outDir) {
  let server;
  try {
    server = await serve(GALLERY_BUNDLE);
    await new Promise((r) => server.listen(0, "127.0.0.1", r));
  } catch (err) {
    return { error: String(err) };
  }
  const url = `http://127.0.0.1:${server.address().port}`;
  const results = {};
  try {
    for (const scheme of ["light", "dark"]) {
      const ctx = await browser.newContext({ viewport: { width: 1440, height: 1200 }, colorScheme: scheme });
      const page = await ctx.newPage();
      await page.goto(url, { waitUntil: "domcontentloaded" });
      await page.waitForTimeout(1000);
      if (scheme === "dark") {
        // Gallery starts in system or light; click toggle if still light
        const hasLight = await page.getByRole("heading", { name: "Light", exact: true }).isVisible().catch(() => false);
        if (hasLight) await page.getByRole("button", { name: "Toggle appearance" }).click().catch(() => {});
        await page.waitForTimeout(300);
      }
      const dom = await runDomAudit(page, scheme);
      // Test Switch thumb displacement on click
      const sw = page.getByRole("switch", { name: "Show captions" }).first();
      let switchCheck = { found: false };
      if (await sw.isVisible().catch(() => false)) {
        const readThumb = (el) => {
          const track = el.firstElementChild;
          const thumb = track?.firstElementChild ?? el.lastElementChild;
          return { checked: el.getAttribute("aria-checked"), thumbX: thumb ? Math.round(thumb.getBoundingClientRect().x) : null };
        };
        const beforeBox = await sw.evaluate(readThumb);
        await sw.click();
        await page.waitForTimeout(300);
        const afterBox = await sw.evaluate(readThumb);
        switchCheck = { found: true, beforeBox, afterBox, thumbMoved: beforeBox.thumbX !== afterBox.thumbX };
      }
      await page.screenshot({ path: join(outDir, `nsh-gallery-${scheme}.png`), fullPage: true });
      results[scheme] = { dom, switchCheck };
      await ctx.close();
    }
  } finally {
    server.close();
  }
  return results;
}

await mkdir(OUT_DIR, { recursive: true });
const browser = await chromium.launch({ executablePath: CHROME_PATH, headless: true });

let webServer;
let nshServer;
try {
  console.log("Launching webServer (frozen web/) and nshServer (frontend/)...");
  [webServer, nshServer] = await Promise.all([launch(null), launch(NSH_BUNDLE)]);
  console.log("Seeding both servers...");
  const [webSeed, nshSeed] = await Promise.all([seedServer(webServer, browser), seedServer(nshServer, browser)]);
  console.log("Seeded:", { webSeed: { ...webSeed, token: "***" }, nshSeed: { ...nshSeed, token: "***" } });

  const webReport = await auditTarget("web", webServer.origin, webSeed, browser, OUT_DIR);
  const nshReport = await auditTarget("nsh", nshServer.origin, nshSeed, browser, OUT_DIR);
  const galleryReport = await auditGallery(browser, OUT_DIR);

  const summary = { web: webReport, nsh: nshReport, gallery: galleryReport };
  await writeFile(join(OUT_DIR, "audit-report.json"), JSON.stringify(summary, null, 2));
  console.log("AUDIT_DONE", join(OUT_DIR, "audit-report.json"));
} finally {
  await browser.close().catch(() => {});
  if (webServer) await webServer.dispose().catch(() => {});
  if (nshServer) await nshServer.dispose().catch(() => {});
}
