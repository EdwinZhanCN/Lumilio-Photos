// A probe-stack check, not a frozen spec (Studio has none): on the packaged
// site against the frozen Server, Studio's preview shows the photo through
// the develop ShaderEffect, raising Exposure brightens it, Save writes the
// sidecar and a reload brings the edit back, and Reset all restores it.
import { expect, test } from "playwright/test";

function withStudioExif(jpeg: Buffer, facts: { taken: string; latitude: number; longitude: number; make: string; model: string; fNumber: number; iso: number }): Buffer {
  if (jpeg[0] !== 0xff || jpeg[1] !== 0xd8) throw new Error("not a JPEG");
  const rational = (degrees: number) => {
    const abs = Math.abs(degrees);
    const d = Math.floor(abs);
    const minutes = (abs - d) * 60;
    const m = Math.floor(minutes);
    const s = Math.round((minutes - m) * 60 * 100);
    const out = Buffer.alloc(24);
    [d, 1, m, 1, s, 100].forEach((value, index) => out.writeUInt32BE(value, index * 4));
    return out;
  };
  const tiff = Buffer.alloc(320);
  tiff.write("MM", 0, "latin1");
  tiff.writeUInt16BE(42, 2);
  tiff.writeUInt32BE(8, 4);
  const entry = (at: number, tag: number, type: number, count: number, value: number | Buffer) => {
    tiff.writeUInt16BE(tag, at);
    tiff.writeUInt16BE(type, at + 2);
    tiff.writeUInt32BE(count, at + 4);
    if (typeof value === "number") tiff.writeUInt32BE(value, at + 8);
    else value.copy(tiff, at + 8);
  };
  let cursor = 170;
  const alloc = (buf: Buffer) => {
    const at = cursor;
    buf.copy(tiff, at);
    cursor += buf.length + (buf.length % 2);
    return at;
  };
  const makeBuf = Buffer.from(`${facts.make}\0`, "latin1");
  const modelBuf = Buffer.from(`${facts.model}\0`, "latin1");
  const makeAt = alloc(makeBuf);
  const modelAt = alloc(modelBuf);
  const fBuf = Buffer.alloc(8);
  fBuf.writeUInt32BE(Math.round(facts.fNumber * 10), 0);
  fBuf.writeUInt32BE(10, 4);
  const fAt = alloc(fBuf);
  const takenBuf = Buffer.from(`${facts.taken}\0`, "latin1");
  const takenAt = alloc(takenBuf);
  const latAt = alloc(rational(facts.latitude));
  const lonAt = alloc(rational(facts.longitude));
  // IFD0 at 8 (4 entries -> 54 bytes -> ends at 62).
  tiff.writeUInt16BE(4, 8);
  entry(10, 0x010f, 2, makeBuf.length, makeAt);
  entry(22, 0x0110, 2, modelBuf.length, modelAt);
  entry(34, 0x8769, 4, 1, 62);
  entry(46, 0x8825, 4, 1, 104);
  tiff.writeUInt32BE(0, 58);
  // Exif IFD at 62 (3 entries -> 42 bytes -> ends at 104).
  tiff.writeUInt16BE(3, 62);
  entry(64, 0x829d, 5, 1, fAt);
  entry(76, 0x8827, 3, 1, Buffer.from([(facts.iso >> 8) & 0xff, facts.iso & 0xff, 0, 0]));
  entry(88, 0x9003, 2, takenBuf.length, takenAt);
  tiff.writeUInt32BE(0, 100);
  // GPS IFD at 104 (5 entries -> 66 bytes -> ends at 170).
  tiff.writeUInt16BE(5, 104);
  entry(106, 0x0000, 1, 4, Buffer.from([2, 3, 0, 0]));
  entry(118, 0x0001, 2, 2, Buffer.from(facts.latitude >= 0 ? "N\0\0\0" : "S\0\0\0", "latin1"));
  entry(130, 0x0002, 5, 3, latAt);
  entry(142, 0x0003, 2, 2, Buffer.from(facts.longitude >= 0 ? "E\0\0\0" : "W\0\0\0", "latin1"));
  entry(154, 0x0004, 5, 3, lonAt);
  tiff.writeUInt32BE(0, 166);
  const header = Buffer.from("Exif\0\0", "latin1");
  const length = Buffer.alloc(2);
  length.writeUInt16BE(2 + header.length + cursor);
  return Buffer.concat([jpeg.subarray(0, 2), Buffer.from([0xff, 0xe1]), length, header, tiff.subarray(0, cursor), jpeg.subarray(2)]);
}

test("Studio previews the photo through the develop shader; Exposure brightens it", async ({ page, browser }) => {
  // Export opens web/'s export dialog; its own Export encodes and downloads.
  const runExport = async (choose?: () => Promise<void>) => {
    // The previous dialog leaves first (it stays in the page while it closes).
    await expect(page.getByRole("dialog", { name: "Export photo" })).toHaveCount(0);
    await page.getByRole("button", { name: "Export", exact: true }).click();
    const dialog = page.getByRole("dialog", { name: "Export photo" });
    await dialog.waitFor();
    if (choose) await choose();
    await dialog.getByRole("button", { name: "Export", exact: true }).click();
  };
  test.setTimeout(120_000);
  const origin = process.env.LUMILIO_E2E_BASE_URL!;
  const login = await fetch(`${origin}/api/v1/auth/login`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify({ username: process.env.PROBE_USERNAME, password: process.env.PROBE_PASSWORD }) });
  const { token } = (await login.json()) as { token: string };
  const auth = { authorization: `Bearer ${token}` };
  const targets = (await (await fetch(`${origin}/api/v1/storage/targets`, { headers: auth })).json()) as { targets: { id: string; role: string }[] };
  const primary = targets.targets.find((target) => target.role === "primary")!;
  // A mid-grey photo with a gradient, so brightening is measurable.
  const painter = await browser.newPage();
  await painter.setContent('<body style="margin:0;width:800px;height:600px;background:linear-gradient(90deg,#303030,#909090)"></body>');
  await painter.setViewportSize({ width: 800, height: 600 });
  // With EXIF (camera make/model, exposure, capture time, and GPS).
  const jpeg = withStudioExif(await painter.screenshot({ type: "jpeg" }), {
    taken: "2025:04:01 10:00:00",
    latitude: 35.0116,
    longitude: 135.7681,
    make: "Canon",
    model: "Canon EOS R5",
    fNumber: 2.8,
    iso: 200,
  });
  await painter.close();
  const form = new FormData();
  form.append("repository_id", primary.id);
  form.append("file", new Blob([jpeg], { type: "image/jpeg" }), `studio-${Date.now()}.jpg`);
  const upload = (await (await fetch(`${origin}/api/v1/assets`, { method: "POST", headers: auth, body: form })).json()) as { receipt_id: string };
  let assetId = "";
  await expect(async () => {
    const ops = (await (await fetch(`${origin}/api/v1/assets/batch/operations?receipt_ids=${upload.receipt_id}`, { headers: auth })).json()) as { operations: { asset_id?: string; terminal: boolean; success: boolean }[] };
    expect(ops.operations[0]?.terminal && ops.operations[0]?.success).toBe(true);
    assetId = ops.operations[0]!.asset_id ?? "";
  }).toPass({ timeout: 60_000 });
  if (!assetId) {
    const list = (await (await fetch(`${origin}/api/v1/assets/list`, { method: "POST", headers: { ...auth, "content-type": "application/json" }, body: JSON.stringify({ pagination: { limit: 1, offset: 0 }, sort_by: "recently_added" }) })).json()) as { items: { media_item?: { primary_asset?: { asset_id: string } } }[] };
    assetId = list.items[0]!.media_item!.primary_asset!.asset_id;
  }
  await expect.poll(async () => (await fetch(`${origin}/api/v1/assets/${assetId}/thumbnail?size=large`, { headers: auth })).status, { timeout: 60_000 }).toBe(200);

  await page.goto("/login");
  await page.getByRole("textbox", { name: "Username" }).fill(process.env.PROBE_USERNAME!);
  await page.getByRole("button", { name: "Continue" }).click();
  await page.getByRole("textbox", { name: "Password" }).fill(process.env.PROBE_PASSWORD!);
  await page.getByRole("button", { name: "Sign in" }).click();
  await page.getByRole("link", { name: "Assets" }).first().waitFor();
  // web/'s bundled faces: requested only once Studio opens, from the app's own
  // files (no CDN), by the page and by the export worker.
  const fontRequests: { url: string; status: number }[] = [];
  page.context().on("requestfinished", async (request) => {
    if (!/\.woff2(\?|$)/.test(request.url())) return;
    fontRequests.push({ url: request.url(), status: (await request.response())?.status() ?? 0 });
  });
  expect(fontRequests).toEqual([]);
  await page.goto(`/studio?assetId=${assetId}`);
  const preview = page.getByTestId("studio-preview");
  await preview.waitFor();
  // Mean brightness of the preview, from a screenshot.
  const brightness = async () => {
    const png = await preview.screenshot();
    return page.evaluate(async (data) => {
      const image = await createImageBitmap(await (await fetch(`data:image/png;base64,${data}`)).blob());
      const canvas = new OffscreenCanvas(image.width, image.height);
      const context = canvas.getContext("2d")!;
      context.drawImage(image, 0, 0);
      const pixels = context.getImageData(0, 0, image.width, image.height).data;
      let sum = 0;
      for (let i = 0; i < pixels.length; i += 4) sum += (pixels[i]! + pixels[i + 1]! + pixels[i + 2]!) / 3;
      return sum / (pixels.length / 4);
    }, png.toString("base64"));
  };
  await expect.poll(brightness, { timeout: 20_000 }).toBeGreaterThan(30);
  const base = await brightness();
  console.log("base brightness", base);
  const slider = page.getByRole("slider", { name: "Exposure" });
  await slider.focus();
  for (let i = 0; i < 20; i++) await page.keyboard.press("ArrowRight");
  await expect.poll(brightness, { timeout: 10_000 }).toBeGreaterThan(base + 20);
  const bright = await brightness();
  console.log("bright brightness", bright);
  // Save writes the develop to the asset's sidecar; reopening Studio loads it.
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page.getByText("Sidecar saved", { exact: true })).toBeVisible();
  const sidecar = (await (await fetch(`${origin}/api/v1/assets/${assetId}/sidecar`, { headers: auth })).json()) as { sidecar?: { adjustments?: { exposure?: number } } };
  expect(sidecar.sidecar?.adjustments?.exposure).toBeGreaterThan(0);
  await page.reload();
  await preview.waitFor();
  await expect(page.getByRole("button", { name: "Save", exact: true })).toBeDisabled();
  await expect.poll(brightness, { timeout: 20_000 }).toBeGreaterThan(base + 20);
  // Export develops the original in the host's worker (the frozen studio-wasm
  // CPU develop) and downloads it: brighter than the original, as the preview.
  const downloaded = page.waitForEvent("download");
  await runExport();
  const file = await (await downloaded).path();
  const exportedBrightness = await page.evaluate(async (bytes) => {
    const image = await createImageBitmap(new Blob([new Uint8Array(bytes)], { type: "image/jpeg" }));
    const canvas = new OffscreenCanvas(image.width, image.height);
    const context = canvas.getContext("2d")!;
    context.drawImage(image, 0, 0);
    const pixels = context.getImageData(0, 0, image.width, image.height).data;
    let sum = 0;
    for (let i = 0; i < pixels.length; i += 4) sum += (pixels[i]! + pixels[i + 1]! + pixels[i + 2]!) / 3;
    return { mean: sum / (pixels.length / 4), width: image.width, height: image.height };
  }, [...(await import("node:fs")).readFileSync(file!)]);
  console.log("export", JSON.stringify(exportedBrightness));
  // The JPEG carries the original's EXIF (web/'s preserveExif): the segment is
  // there, IFD0 still points at the GPS IFD, and no thumbnail IFD follows.
  const exported = (await import("node:fs")).readFileSync(file!);
  const app1 = exported.indexOf(Buffer.from("Exif\0\0", "latin1"));
  expect(app1).toBeGreaterThan(0);
  const tiff = app1 + 6;
  const little = exported.readUInt16BE(tiff) === 0x4949;
  const u16 = (o: number) => (little ? exported.readUInt16LE(tiff + o) : exported.readUInt16BE(tiff + o));
  const u32 = (o: number) => (little ? exported.readUInt32LE(tiff + o) : exported.readUInt32BE(tiff + o));
  const ifd0 = u32(4);
  const tags = Array.from({ length: u16(ifd0) }, (_, i) => u16(ifd0 + 2 + i * 12));
  expect(tags).toContain(0x8825);
  expect(u32(ifd0 + 2 + tags.length * 12)).toBe(0);
  expect(exportedBrightness.width).toBe(800);
  // The CPU export and the GPU preview develop the same way: means within a few levels.
  expect(Math.abs(exportedBrightness.mean - bright)).toBeLessThan(6);
  // A 1:1 crop: the export is the centred square of the 800 × 600 photo.
  await page.getByRole("combobox", { name: "Aspect ratio" }).click();
  await page.getByRole("option", { name: "1:1", exact: true }).click();
  const squared = page.waitForEvent("download");
  await runExport();
  const square = await page.evaluate(async (bytes) => {
    const image = await createImageBitmap(new Blob([new Uint8Array(bytes)], { type: "image/jpeg" }));
    return { width: image.width, height: image.height };
  }, [...(await import("node:fs")).readFileSync((await (await squared).path())!)]);
  expect(square).toEqual({ width: 600, height: 600 });
  // The crop box dragged on the photo: Free, then the bottom-right handle up
  // and left by 200 × 150 display px (0.8 px per source px) crops to about
  // 550 × 412; one Undo returns the state before the drag.
  const exportSize = async () => {
    const download = page.waitForEvent("download");
    await runExport();
    return page.evaluate(async (bytes) => {
      const image = await createImageBitmap(new Blob([new Uint8Array(bytes)], { type: "image/jpeg" }));
      return { width: image.width, height: image.height };
    }, [...(await import("node:fs")).readFileSync((await (await download).path())!)]);
  };
  await page.getByRole("combobox", { name: "Aspect ratio" }).click();
  await page.getByRole("option", { name: "Free", exact: true }).click();
  await page.getByRole("button", { name: "Crop", exact: true }).click();
  const handle = (await page.getByTestId("crop-handle-se").boundingBox())!;
  await page.mouse.move(handle.x + handle.width / 2, handle.y + handle.height / 2);
  await page.mouse.down();
  for (let step = 1; step <= 10; step++) await page.mouse.move(handle.x + handle.width / 2 - 20 * step, handle.y + handle.height / 2 - 15 * step);
  await page.mouse.up();
  await page.getByRole("button", { name: "Crop", exact: true }).click();
  const dragged = await exportSize();
  console.log("dragged crop", JSON.stringify(dragged));
  expect(Math.abs(dragged.width - 550)).toBeLessThan(4);
  expect(Math.abs(dragged.height - 412)).toBeLessThan(4);
  await page.getByRole("button", { name: "Undo", exact: true }).click();
  // Undo returns the state before the drag: Free with no crop (the whole photo).
  expect(await exportSize()).toEqual({ width: 800, height: 600 });
  // The dialog's choices reach the file: a PNG at a 400 px long edge.
  const png = page.waitForEvent("download");
  await runExport(async () => {
    const dialog = page.getByRole("dialog", { name: "Export photo" });
    await dialog.getByRole("combobox", { name: "Format" }).click();
    await page.getByRole("option", { name: "PNG", exact: true }).click();
    await dialog.getByRole("combobox", { name: "Size" }).click();
    await page.getByRole("option", { name: "Long edge", exact: true }).click();
    await dialog.getByRole("textbox", { name: "Long edge (px)" }).fill("400");
    await expect(dialog.getByRole("list", { name: "Estimated output" })).toContainText("400 × 300");
  });
  const pngDownload = await png;
  expect(pngDownload.suggestedFilename()).toMatch(/-lumilio\.png$/);
  const pngSize = await page.evaluate(async (bytes) => {
    const blob = new Blob([new Uint8Array(bytes)]);
    const head = new Uint8Array(await blob.slice(0, 8).arrayBuffer());
    const image = await createImageBitmap(blob);
    return { png: head[1] === 0x50 && head[2] === 0x4e && head[3] === 0x47, width: image.width, height: image.height };
  }, [...(await import("node:fs")).readFileSync((await pngDownload.path())!)]);
  expect(pngSize).toEqual({ png: true, width: 400, height: 300 });
  // A WebP carries the EXIF too: an extended header (VP8X, EXIF flag) and an
  // EXIF chunk with the original's GPS pointer; it still decodes.
  const webp = page.waitForEvent("download");
  await runExport(async () => {
    const dialog = page.getByRole("dialog", { name: "Export photo" });
    await dialog.getByRole("combobox", { name: "Format" }).click();
    await page.getByRole("option", { name: "WEBP", exact: true }).click();
  });
  const webpBytes = (await import("node:fs")).readFileSync((await (await webp).path())!);
  expect(webpBytes.toString("latin1", 12, 16)).toBe("VP8X");
  expect(webpBytes[20]! & 0x08).toBe(0x08);
  const exifAt = webpBytes.indexOf(Buffer.from("EXIF", "latin1"), 30);
  expect(exifAt).toBeGreaterThan(0);
  const webpTiff = exifAt + 8;
  const webpLittle = webpBytes.readUInt16BE(webpTiff) === 0x4949;
  const w16 = (o: number) => (webpLittle ? webpBytes.readUInt16LE(webpTiff + o) : webpBytes.readUInt16BE(webpTiff + o));
  const w32 = (o: number) => (webpLittle ? webpBytes.readUInt32LE(webpTiff + o) : webpBytes.readUInt32BE(webpTiff + o));
  const webpIfd = w32(4);
  expect(Array.from({ length: w16(webpIfd) }, (_, i) => w16(webpIfd + 2 + i * 12))).toContain(0x8825);
  const decoded = await page.evaluate(async (bytes) => {
    const image = await createImageBitmap(new Blob([new Uint8Array(bytes)], { type: "image/webp" }));
    return { width: image.width, height: image.height };
  }, [...webpBytes]);
  expect(decoded).toEqual({ width: 400, height: 300 });
  await page.getByRole("button", { name: "Reset all adjustments" }).click();
  await expect.poll(async () => Math.abs((await brightness()) - base), { timeout: 10_000 }).toBeLessThan(2);

  // A text layer: shown over the preview, saved in the sidecar, and drawn into
  // the export. The photo is a grey gradient, so white pixels are the text.
  await page.getByRole("button", { name: "Add text", exact: true }).click();
  const layer = page.getByRole("group", { name: "Text 1" });
  await layer.getByRole("textbox", { name: "Text", exact: true }).fill("LUMILIO");
  await expect(page.getByTestId("text-overlay").getByText("LUMILIO", { exact: true })).toBeVisible();
  // The preview sets it in the layer's family, from a face the app ships.
  await expect.poll(() => page.getByTestId("text-overlay").getByText("LUMILIO", { exact: true }).evaluate((node) => getComputedStyle(node).fontFamily)).toContain("Plus Jakarta Sans");
  await expect.poll(() => fontRequests.filter((request) => new URL(request.url).origin === new URL(origin).origin && request.status === 200).length).toBeGreaterThanOrEqual(27);
  expect(fontRequests.every((request) => new URL(request.url).origin === new URL(origin).origin)).toBe(true);
  await layer.getByRole("switch", { name: "Outline", exact: true }).click();
  await layer.getByRole("combobox", { name: "Weight" }).click();
  await page.getByRole("option", { name: "800", exact: true }).click();
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect.poll(async () => {
    const body = (await (await fetch(`${origin}/api/v1/assets/${assetId}/sidecar`, { headers: auth })).json()) as { sidecar?: { layers?: { type: string; text: string; font?: { weight?: number }; stroke?: unknown }[] } };
    return body.sidecar?.layers?.map((item) => `${item.type}:${item.text}:${item.font?.weight}:${item.stroke ? "outline" : "plain"}`);
  }).toEqual(["text:LUMILIO:800:outline"]);
  const texted = page.waitForEvent("download");
  await runExport();
  const white = await page.evaluate(async (bytes) => {
    const image = await createImageBitmap(new Blob([new Uint8Array(bytes)]));
    const canvas = new OffscreenCanvas(image.width, image.height);
    const context = canvas.getContext("2d")!;
    context.drawImage(image, 0, 0);
    const pixels = context.getImageData(0, 0, image.width, image.height).data;
    let light = 0;
    let dark = 0;
    for (let i = 0; i < pixels.length; i += 4) {
      if (pixels[i]! > 235 && pixels[i + 1]! > 235 && pixels[i + 2]! > 235) light++;
      if (pixels[i]! < 20 && pixels[i + 1]! < 20 && pixels[i + 2]! < 20) dark++;
    }
    return { light, dark };
  }, [...(await import("node:fs")).readFileSync((await (await texted).path())!)]);
  // White glyphs, and (the photo's darkest grey is 0x30) a black outline.
  console.log("text pixels", JSON.stringify(white));
  console.log("font requests", fontRequests.length, fontRequests.slice(0, 2).map((request) => request.url).join(" "));
  expect(white.light).toBeGreaterThan(200);
  expect(white.dark).toBeGreaterThan(100);
  // Text edits are in Undo: the weight, the outline, the typed text, then the layer.
  const overlay = page.getByTestId("text-overlay");
  await page.getByRole("button", { name: "Undo", exact: true }).click();
  await expect(layer.getByRole("combobox", { name: "Weight" })).toContainText("400");
  await page.getByRole("button", { name: "Undo", exact: true }).click();
  await expect(layer.getByRole("switch", { name: "Outline", exact: true })).not.toBeChecked();
  await page.getByRole("button", { name: "Undo", exact: true }).click();
  await expect(overlay.getByText("Your text", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Undo", exact: true }).click();
  await expect(overlay.getByText("Your text", { exact: true })).toHaveCount(0);
  await expect(page.getByText("No text yet. Add a layer, or apply a frame preset.", { exact: true })).toBeVisible();

  // A white border of 0.05 of the short edge: in the preview, the sidecar and
  // the export. At a 400 px long edge the 800 × 600 photo becomes 372 × 279
  // inside a 14 px border: 400 × 307, its corner the frame's white.
  const border = page.getByRole("group", { name: "Frame" }).getByRole("slider", { name: "Border width" });
  await border.focus();
  for (let i = 0; i < 10; i++) await page.keyboard.press("ArrowRight");
  await expect(page.getByTestId("studio-frame")).toBeVisible();
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect.poll(async () => {
    const body = (await (await fetch(`${origin}/api/v1/assets/${assetId}/sidecar`, { headers: auth })).json()) as { sidecar?: { canvas?: { pad?: { top: number; bottom: number } } } };
    return body.sidecar?.canvas?.pad;
  }).toMatchObject({ top: 0.05, bottom: 0.05 });
  const framed = page.waitForEvent("download");
  await runExport();
  const framedFacts = await page.evaluate(async (bytes) => {
    const image = await createImageBitmap(new Blob([new Uint8Array(bytes)]));
    const canvas = new OffscreenCanvas(image.width, image.height);
    const context = canvas.getContext("2d")!;
    context.drawImage(image, 0, 0);
    const corner = context.getImageData(2, 2, 1, 1).data;
    return { width: image.width, height: image.height, corner: [corner[0], corner[1], corner[2]] };
  }, [...(await import("node:fs")).readFileSync((await (await framed).path())!)]);
  console.log("framed", JSON.stringify(framedFacts));
  expect(framedFacts.width).toBe(400);
  expect(Math.abs(framedFacts.height - 307)).toBeLessThanOrEqual(1);
  expect(Math.min(...framedFacts.corner.map(Number))).toBeGreaterThan(240);
  // Outer corners and a vignette: the WebP's corner is transparent, and the
  // white border's top middle is dimmed (1 − t²·0.5 at t ≈ 0.6 ≈ 0.82).
  const frameGroup = page.getByRole("group", { name: "Frame" });
  await frameGroup.getByRole("slider", { name: "Outer corners" }).focus();
  for (let i = 0; i < 10; i++) await page.keyboard.press("ArrowRight");
  await frameGroup.getByRole("slider", { name: "Vignette" }).focus();
  for (let i = 0; i < 10; i++) await page.keyboard.press("ArrowRight");
  const rounded = page.waitForEvent("download");
  await runExport();
  const roundedFacts = await page.evaluate(async (bytes) => {
    const image = await createImageBitmap(new Blob([new Uint8Array(bytes)]));
    const canvas = new OffscreenCanvas(image.width, image.height);
    const context = canvas.getContext("2d")!;
    context.drawImage(image, 0, 0);
    const corner = context.getImageData(0, 0, 1, 1).data;
    const top = context.getImageData(Math.floor(image.width / 2), 3, 1, 1).data;
    return { cornerAlpha: corner[3], top: top[0] };
  }, [...(await import("node:fs")).readFileSync((await (await rounded).path())!)]);
  console.log("rounded", JSON.stringify(roundedFacts));
  expect(roundedFacts.cornerAlpha).toBeLessThan(20);
  expect(roundedFacts.top).toBeLessThan(235);
  // Reset border clears the frame in one step, and Undo brings it back.
  await frameGroup.getByRole("button", { name: "Reset border", exact: true }).click();
  await expect(page.getByTestId("studio-frame")).toHaveCount(0);
  await page.getByRole("button", { name: "Undo", exact: true }).click();
  await expect(page.getByTestId("studio-frame")).toBeVisible();

  // Utilities' Edited lists the photo opened in Studio, and reopens it there.
  await page.goto("/collections/utilities/edited");
  const edited = page.getByRole("link", { name: /^studio-\d+\.jpg$/ });
  await expect(edited).toHaveCount(1);
  await edited.click();
  await expect(page).toHaveURL(/\/studio\?assetId=/);

  // Another family: the preview follows it, and Han text goes to Noto Sans SC.
  await page.getByRole("button", { name: "Add text", exact: true }).click();
  const second = page.getByRole("group", { name: "Text 1" });
  await second.getByRole("combobox", { name: "Font" }).click();
  await page.getByRole("option", { name: "Playfair Display", exact: true }).click();
  const shown = page.getByTestId("text-overlay").getByText("Your text", { exact: true });
  await expect.poll(() => shown.evaluate((node) => getComputedStyle(node).fontFamily)).toContain("Playfair Display");
  await second.getByRole("textbox", { name: "Text", exact: true }).fill("海滩");
  await expect.poll(() => page.getByTestId("text-overlay").getByText("海滩", { exact: true }).evaluate((node) => getComputedStyle(node).fontFamily)).toContain("Noto Sans SC");

  // Clean up the manual layer, then verify EXIF presets: logo tint + scrim.
  await second.getByRole("button", { name: "Remove", exact: true }).click();
  await expect(page.getByText("This photo has no camera EXIF", { exact: false })).toHaveCount(0);

  // Info bar · Model expands model text + tinted Canon wordmark (#cc0011) into preview & export.
  const infoBar = page.getByRole("group", { name: "Info bar" });
  await infoBar.getByRole("button", { name: "Model", exact: true }).click();
  await expect(page.getByTestId("studio-frame")).toBeVisible();
  await expect(page.getByTestId("text-overlay").getByText("Canon EOS R5", { exact: true })).toBeVisible();
  await expect(page.getByTestId("logo-overlay").locator("img")).toBeVisible();
  const barExport = page.waitForEvent("download");
  await runExport();
  const barFacts = await page.evaluate(async (bytes) => {
    const image = await createImageBitmap(new Blob([new Uint8Array(bytes)]));
    const canvas = new OffscreenCanvas(image.width, image.height);
    const context = canvas.getContext("2d")!;
    context.drawImage(image, 0, 0);
    const pixels = context.getImageData(0, Math.floor(image.height * 0.85), image.width, image.height - Math.floor(image.height * 0.85)).data;
    let redPixels = 0;
    let darkPixels = 0;
    for (let i = 0; i < pixels.length; i += 4) {
      const r = pixels[i]!;
      const g = pixels[i + 1]!;
      const b = pixels[i + 2]!;
      if (r > 150 && g < 60 && b < 60) redPixels++;
      if (r < 60 && g < 60 && b < 60) darkPixels++;
    }
    return { redPixels, darkPixels };
  }, [...(await import("node:fs")).readFileSync((await (await barExport).path())!)]);
  console.log("preset bar-id pixels", JSON.stringify(barFacts));
  expect(barFacts.redPixels).toBeGreaterThan(20);
  expect(barFacts.darkPixels).toBeGreaterThan(20);

  // On photo · Corners renders the scrim canvas, date, model, EXIF, and Canon logo.
  const overlayGroup = page.getByRole("group", { name: "On photo" });
  await overlayGroup.getByRole("button", { name: "Corners", exact: true }).click();
  await expect(page.getByTestId("studio-scrim")).toBeVisible();
  await expect(page.getByTestId("text-overlay").getByText("2025.04.01", { exact: true })).toBeVisible();
  await expect(page.getByTestId("text-overlay").getByText("f/2.8   |   ISO 200", { exact: true })).toBeVisible();
  const scrimExport = page.waitForEvent("download");
  await runExport();
  const scrimFacts = await page.evaluate(async (bytes) => {
    const image = await createImageBitmap(new Blob([new Uint8Array(bytes)]));
    const canvas = new OffscreenCanvas(image.width, image.height);
    const context = canvas.getContext("2d")!;
    context.drawImage(image, 0, 0);
    const topMid = context.getImageData(Math.floor(image.width / 2), 10, 1, 1).data;
    const bottomMid = context.getImageData(Math.floor(image.width / 2), Math.floor(image.height * 0.9), 1, 1).data;
    return { topLuma: topMid[0]!, bottomLuma: bottomMid[0]! };
  }, [...(await import("node:fs")).readFileSync((await (await scrimExport).path())!)]);
  console.log("scrim luma", JSON.stringify(scrimFacts));
  expect(scrimFacts.topLuma - scrimFacts.bottomLuma).toBeGreaterThan(20);

  // Remove frame clears scrim, preset frame, and preset layers.
  await page.getByRole("button", { name: "Remove frame", exact: true }).click();
  await expect(page.getByTestId("studio-scrim")).toHaveCount(0);
  await expect(page.getByTestId("studio-frame")).toHaveCount(0);
  await expect(page.getByTestId("text-overlay").getByText("Canon EOS R5", { exact: true })).toHaveCount(0);
});
