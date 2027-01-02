// Studio's preview shows the photo through the develop ShaderEffect, raising
// Exposure brightens it, Save writes the sidecar and a reload brings the edit
// back; exports carry the develop, the crop, the chosen format and size, the
// original's EXIF, text layers and frames; Reset all restores the photo;
// Utilities' Edited reopens it, a text layer takes another family, and the
// presets print the photo's EXIF in the preview and the export.
import { readFileSync } from "node:fs";
import { expect, test } from "../fixtures/test";
import { LoginPage } from "../pages/login.page";
import { baseURL } from "../support/api";
import { withCameraExif } from "../support/exif";
import { t } from "../support/i18n";

test("@library Studio previews the photo through the develop shader; Exposure brightens it", async ({ page, browser, workspace }) => {
  // Export opens the export dialog; its own Export encodes and downloads.
  const runExport = async (choose?: () => Promise<void>) => {
    // The previous dialog leaves first (it stays in the page while it closes).
    await expect(page.getByRole("dialog", { name: t("photoExport.title") })).toHaveCount(0);
    await page.getByRole("button", { name: t("photoExport.confirm"), exact: true }).click();
    const dialog = page.getByRole("dialog", { name: t("photoExport.title") });
    await dialog.waitFor();
    if (choose) await choose();
    await dialog.getByRole("button", { name: t("photoExport.confirm"), exact: true }).click();
  };
  test.setTimeout(300_000);
  const origin = baseURL;
  const auth = { authorization: `Bearer ${workspace.token}` };
  // A mid-grey photo with a gradient, so brightening is measurable.
  const painter = await browser.newPage();
  await painter.setContent('<body style="margin:0;width:800px;height:600px;background:linear-gradient(90deg,#303030,#909090)"></body>');
  await painter.setViewportSize({ width: 800, height: 600 });
  // With EXIF (camera make/model, exposure, capture time, and GPS).
  const jpeg = withCameraExif(await painter.screenshot({ type: "jpeg" }), {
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
  form.append("repository_id", workspace.repositoryId);
  form.append("file", new Blob([new Uint8Array(jpeg)], { type: "image/jpeg" }), `studio-${Date.now()}.jpg`);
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

  await new LoginPage(page).signIn(workspace.username, workspace.password);
  // The tool rail switches the side panel: Develop, Crop, Frame and Text.
  const tool = (key: string) => page.getByRole("button", { name: t(key), exact: true }).click();
  // The bundled faces: requested only once Studio opens, from the app's own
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
  const slider = page.getByRole("slider", { name: t("studio.develop.exposure") });
  await slider.focus();
  for (let i = 0; i < 20; i++) await page.keyboard.press("ArrowRight");
  await expect.poll(brightness, { timeout: 10_000 }).toBeGreaterThan(base + 20);
  const bright = await brightness();
  // Save writes the develop to the asset's sidecar; reopening Studio loads it.
  await page.getByRole("button", { name: t("studio.editor.save"), exact: true }).click();
  await expect(page.getByText(t("studio.editor.savedToast"), { exact: true })).toBeVisible();
  const sidecar = (await (await fetch(`${origin}/api/v1/assets/${assetId}/sidecar`, { headers: auth })).json()) as { sidecar?: { adjustments?: { exposure?: number } } };
  expect(sidecar.sidecar?.adjustments?.exposure).toBeGreaterThan(0);
  await page.reload();
  await preview.waitFor();
  await expect(page.getByRole("button", { name: t("studio.editor.save"), exact: true })).toBeDisabled();
  await expect.poll(brightness, { timeout: 20_000 }).toBeGreaterThan(base + 20);
  // Export develops the original in the host's worker (the studio-wasm CPU
  // develop) and downloads it: brighter than the original, as the preview.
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
  }, [...readFileSync(file!)]);
  // The JPEG carries the original's EXIF: the segment is
  // there, IFD0 still points at the GPS IFD, and no thumbnail IFD follows.
  const exported = readFileSync(file!);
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
  await tool("studio.tab.crop");
  await page.getByRole("combobox", { name: t("studio.crop.aspect") }).click();
  await page.getByRole("option", { name: "1:1", exact: true }).click();
  const squared = page.waitForEvent("download");
  await runExport();
  const square = await page.evaluate(async (bytes) => {
    const image = await createImageBitmap(new Blob([new Uint8Array(bytes)], { type: "image/jpeg" }));
    return { width: image.width, height: image.height };
  }, [...readFileSync((await (await squared).path())!)]);
  expect(square).toEqual({ width: 600, height: 600 });
  // The crop box dragged on the photo: Free, then the bottom-right handle up
  // and left by 200 × 150 display px crops the 800 × 600 photo by that much
  // at the preview's scale; one Undo returns the state before the drag.
  const exportSize = async () => {
    const download = page.waitForEvent("download");
    await runExport();
    return page.evaluate(async (bytes) => {
      const image = await createImageBitmap(new Blob([new Uint8Array(bytes)], { type: "image/jpeg" }));
      return { width: image.width, height: image.height };
    }, [...readFileSync((await (await download).path())!)]);
  };
  await page.getByRole("combobox", { name: t("studio.crop.aspect") }).click();
  await page.getByRole("option", { name: t("studio.crop.free"), exact: true }).click();
  // The Crop tool shows the crop box's handles over the whole photo.
  const handle = (await page.getByTestId("crop-handle-se").boundingBox())!;
  const corner = (await page.getByTestId("crop-handle-nw").boundingBox())!;
  // Display px per source px: the crop box spans the whole photo.
  const scale = (handle.x - corner.x) / 800;
  await page.mouse.move(handle.x + handle.width / 2, handle.y + handle.height / 2);
  await page.mouse.down();
  for (let step = 1; step <= 10; step++) await page.mouse.move(handle.x + handle.width / 2 - 20 * step, handle.y + handle.height / 2 - 15 * step);
  await page.mouse.up();
  const dragged = await exportSize();
  expect(Math.abs(dragged.width - (800 - 200 / scale))).toBeLessThan(4);
  expect(Math.abs(dragged.height - (600 - 150 / scale))).toBeLessThan(4);
  await page.getByRole("button", { name: t("studio.editor.undo"), exact: true }).click();
  // Undo returns the state before the drag: Free with no crop (the whole photo).
  expect(await exportSize()).toEqual({ width: 800, height: 600 });
  // The dialog's choices reach the file: a PNG at a 400 px long edge.
  const png = page.waitForEvent("download");
  await runExport(async () => {
    const dialog = page.getByRole("dialog", { name: t("photoExport.title") });
    await dialog.getByRole("combobox", { name: t("photoExport.format") }).click();
    await page.getByRole("option", { name: "PNG", exact: true }).click();
    await dialog.getByRole("combobox", { name: t("photoExport.size") }).click();
    await page.getByRole("option", { name: t("photoExport.longEdge"), exact: true }).click();
    await dialog.getByRole("textbox", { name: t("photoExport.longEdgePx") }).fill("400");
    await expect(dialog.getByRole("list", { name: t("photoExport.output") })).toContainText("400 × 300");
  });
  const pngDownload = await png;
  expect(pngDownload.suggestedFilename()).toMatch(/-lumilio\.png$/);
  const pngSize = await page.evaluate(async (bytes) => {
    const blob = new Blob([new Uint8Array(bytes)]);
    const head = new Uint8Array(await blob.slice(0, 8).arrayBuffer());
    const image = await createImageBitmap(blob);
    return { png: head[1] === 0x50 && head[2] === 0x4e && head[3] === 0x47, width: image.width, height: image.height };
  }, [...readFileSync((await pngDownload.path())!)]);
  expect(pngSize).toEqual({ png: true, width: 400, height: 300 });
  // A WebP carries the EXIF too: an extended header (VP8X, EXIF flag) and an
  // EXIF chunk with the original's GPS pointer; it still decodes.
  const webp = page.waitForEvent("download");
  await runExport(async () => {
    const dialog = page.getByRole("dialog", { name: t("photoExport.title") });
    await dialog.getByRole("combobox", { name: t("photoExport.format") }).click();
    await page.getByRole("option", { name: "WEBP", exact: true }).click();
  });
  const webpBytes = readFileSync((await (await webp).path())!);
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
  await tool("studio.tab.develop");
  await page.getByRole("button", { name: t("studio.develop.resetAll") }).click();
  await expect.poll(async () => Math.abs((await brightness()) - base), { timeout: 10_000 }).toBeLessThan(2);

  // A text layer: shown over the preview, saved in the sidecar, and drawn into
  // the export. The photo is a grey gradient, so white pixels are the text.
  await tool("studio.tab.text");
  await page.getByRole("button", { name: t("studio.text.add"), exact: true }).click();
  // The Text panel edits the selected layer; its text commits when the field
  // loses focus.
  const layer = page;
  const content = layer.getByRole("textbox", { name: t("studio.text.content"), exact: true });
  await content.fill("LUMILIO");
  await content.blur();
  await expect(page.getByTestId("text-overlay").getByText("LUMILIO", { exact: true })).toBeVisible();
  // The preview sets it in the layer's family, from a face the app ships.
  await expect.poll(() => page.getByTestId("text-overlay").getByText("LUMILIO", { exact: true }).evaluate((node) => getComputedStyle(node).fontFamily)).toContain("Plus Jakarta Sans");
  await expect.poll(() => fontRequests.filter((request) => new URL(request.url).origin === new URL(origin).origin && request.status === 200).length).toBeGreaterThanOrEqual(27);
  expect(fontRequests.every((request) => new URL(request.url).origin === new URL(origin).origin)).toBe(true);
  await layer.getByRole("switch", { name: t("studio.text.outline"), exact: true }).click();
  await layer.getByRole("combobox", { name: t("studio.text.weight") }).click();
  await page.getByRole("option", { name: "800", exact: true }).click();
  await page.getByRole("button", { name: t("studio.editor.save"), exact: true }).click();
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
  }, [...readFileSync((await (await texted).path())!)]);
  // White glyphs, and (the photo's darkest grey is 0x30) a black outline.
  expect(white.light).toBeGreaterThan(200);
  expect(white.dark).toBeGreaterThan(50);
  // Text edits are in Undo: the weight, the outline, the typed text, then the layer.
  const overlay = page.getByTestId("text-overlay");
  await page.getByRole("button", { name: t("studio.editor.undo"), exact: true }).click();
  await expect(layer.getByRole("combobox", { name: t("studio.text.weight") })).toContainText("400");
  await page.getByRole("button", { name: t("studio.editor.undo"), exact: true }).click();
  await expect(layer.getByRole("switch", { name: t("studio.text.outline"), exact: true })).not.toBeChecked();
  await page.getByRole("button", { name: t("studio.editor.undo"), exact: true }).click();
  await expect(overlay.getByText(t("studio.text.newLayer"), { exact: true })).toBeVisible();
  await page.getByRole("button", { name: t("studio.editor.undo"), exact: true }).click();
  await expect(overlay.getByText(t("studio.text.newLayer"), { exact: true })).toHaveCount(0);
  await expect(page.getByText(t("studio.text.empty"), { exact: true })).toBeVisible();

  // A white border of 0.05 of the short edge: in the preview, the sidecar and
  // the export. At a 400 px long edge the 800 × 600 photo becomes 372 × 279
  // inside a 14 px border: 400 × 307, its corner the frame's white. The Frame
  // panel's Border section opens from its heading.
  await tool("studio.tab.frame");
  const frame = page.getByRole("complementary", { name: t("studio.tab.frame") });
  await frame.getByRole("button", { name: t("studio.frame.border"), exact: true }).click();
  const border = frame.getByRole("slider", { name: t("studio.frame.padding") });
  await border.focus();
  for (let i = 0; i < 10; i++) await page.keyboard.press("ArrowRight");
  await expect(page.getByTestId("studio-frame")).toBeVisible();
  await page.getByRole("button", { name: t("studio.editor.save"), exact: true }).click();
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
  }, [...readFileSync((await (await framed).path())!)]);
  expect(framedFacts.width).toBe(400);
  expect(Math.abs(framedFacts.height - 307)).toBeLessThanOrEqual(1);
  expect(Math.min(...framedFacts.corner.map(Number))).toBeGreaterThan(240);
  // Outer corners (0.05) and a vignette (0.5, in steps of 0.02): the WebP's
  // corner is transparent, and the white border's top middle is dimmed
  // (1 − t²·0.5 at t ≈ 0.6 ≈ 0.82).
  await frame.getByRole("slider", { name: t("studio.frame.outerRadius") }).focus();
  for (let i = 0; i < 10; i++) await page.keyboard.press("ArrowRight");
  await frame.getByRole("slider", { name: t("studio.frame.vignette") }).focus();
  for (let i = 0; i < 25; i++) await page.keyboard.press("ArrowRight");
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
  }, [...readFileSync((await (await rounded).path())!)]);
  expect(roundedFacts.cornerAlpha).toBeLessThan(20);
  expect(roundedFacts.top).toBeLessThan(235);
  // Frosted: the border is the photo blurred and dimmed to 84 %. At the top
  // middle the vignette is the same on both sides of the photo's edge.
  await frame.getByRole("radio", { name: t("studio.frame.frosted"), exact: true }).click();
  const frosted = page.waitForEvent("download");
  await runExport();
  const dimmed = await page.evaluate(async (bytes) => {
    const image = await createImageBitmap(new Blob([new Uint8Array(bytes)]));
    const canvas = new OffscreenCanvas(image.width, image.height);
    const context = canvas.getContext("2d")!;
    context.drawImage(image, 0, 0);
    const level = (y: number) => context.getImageData(Math.floor(image.width / 2), y, 1, 1).data[0]!;
    return level(8) / level(20);
  }, [...readFileSync((await (await frosted).path())!)]);
  expect(Math.abs(dimmed - 0.84)).toBeLessThan(0.07);
  // Reset border clears the frame in one step, and Undo brings it back.
  await frame.getByRole("button", { name: t("studio.frame.resetBorder"), exact: true }).click();
  await expect(page.getByTestId("studio-frame")).toHaveCount(0);
  await page.getByRole("button", { name: t("studio.editor.undo"), exact: true }).click();
  await expect(page.getByTestId("studio-frame")).toBeVisible();

  // Utilities' Edited lists the photo whose edit was saved, and reopens it in Studio.
  await page.goto("/collections/utilities/edited");
  const edited = page.getByRole("link", { name: /^studio-\d+\.jpg$/ });
  await expect(edited).toHaveCount(1);
  await edited.click();
  await expect(page).toHaveURL(/\/studio\?assetId=/);

  // Another family: the preview follows it, and Han text goes to Noto Sans SC.
  await tool("studio.tab.text");
  await page.getByRole("button", { name: t("studio.text.add"), exact: true }).click();
  const second = page;
  await second.getByRole("combobox", { name: t("studio.text.font") }).click();
  await page.getByRole("option", { name: "Playfair Display", exact: true }).click();
  const shown = page.getByTestId("text-overlay").getByText(t("studio.text.newLayer"), { exact: true });
  await expect.poll(() => shown.evaluate((node) => getComputedStyle(node).fontFamily)).toContain("Playfair Display");
  await second.getByRole("textbox", { name: t("studio.text.content"), exact: true }).fill("海滩");
  await second.getByRole("textbox", { name: t("studio.text.content"), exact: true }).blur();
  await expect.poll(() => page.getByTestId("text-overlay").getByText("海滩", { exact: true }).evaluate((node) => getComputedStyle(node).fontFamily)).toContain("Noto Sans SC");

  // The layer's Delete, in its row of the layer list, removes it.
  await page
    .getByRole("list", { name: t("studio.text.layers") })
    .getByRole("listitem")
    .filter({ has: page.getByRole("button", { name: "海滩", exact: true }) })
    .getByRole("button", { name: t("common.delete"), exact: true })
    .click();
  await expect(page.getByTestId("text-overlay").getByText("海滩", { exact: true })).toHaveCount(0);

  // The presets print the photo's EXIF (the panel has no note that it is
  // missing). Info bar · Model draws the model and the tinted Canon symbol,
  // in the preview and in the export.
  await tool("studio.tab.frame");
  await expect(frame.getByRole("button", { name: t("studio.frame.templates"), exact: true })).toHaveAttribute("aria-expanded", "true");
  await expect(frame.getByText(t("studio.frame.noExif"))).toHaveCount(0);
  await frame
    .getByRole("group", { name: t("studio.frame.family.bar") })
    .getByRole("button", { name: t("studio.frame.template.barId"), exact: true })
    .click();
  await expect(page.getByTestId("studio-frame")).toBeVisible();
  await expect(page.getByTestId("text-overlay").getByText("Canon EOS R5", { exact: true })).toBeVisible();
  await expect(page.getByTestId("logo-overlay").getByTestId(/^studio-logo-canon-/)).toBeVisible();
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
  }, [...readFileSync((await (await barExport).path())!)]);
  expect(barFacts.redPixels).toBeGreaterThan(20);
  expect(barFacts.darkPixels).toBeGreaterThan(20);

  // On photo · Corners draws the scrim, the date, the model, the exposure and
  // the logo; the export is darker at the bottom than at the top.
  await frame
    .getByRole("group", { name: t("studio.frame.family.overlay") })
    .getByRole("button", { name: t("studio.frame.template.overlayCorners"), exact: true })
    .click();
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
  }, [...readFileSync((await (await scrimExport).path())!)]);
  expect(scrimFacts.topLuma - scrimFacts.bottomLuma).toBeGreaterThan(20);

  // Remove frame clears the scrim, the preset's frame and its layers.
  await frame.getByRole("button", { name: t("studio.frame.clear"), exact: true }).click();
  await expect(page.getByTestId("studio-scrim")).toHaveCount(0);
  await expect(page.getByTestId("studio-frame")).toHaveCount(0);
  await expect(page.getByTestId("text-overlay").getByText("Canon EOS R5", { exact: true })).toHaveCount(0);
});
