// Its hex colours are image content colours (contract 6): asserting template defaults.
import { describe, expect, test } from "nsh/test";
import { expandTemplate, expandWithInk } from "./expandTemplate";
import { extractFrameExif } from "./frameExif";
import { FRAME_TEMPLATES, findTemplate } from "./frameTemplates";
import { normalizeCanvasSpec } from "./canvasSpec";
import { DEFAULT_ADJUSTMENTS, sidecarRequest } from "./developConfig";
import { isLogoLayer, isTextLayer, normalizeLayers } from "./layers";

const hasselbladExif = extractFrameExif({
  Make: "Hasselblad",
  Model: "X2D 100C",
  LensModel: "XCD 55V",
  FocalLength: "55 mm",
  FNumber: 2.5,
  ExposureTime: "1/250",
  ISO: 64,
  DateTimeOriginal: "2026:05:12 10:00:00",
});

const appleExif = extractFrameExif({
  Make: "Apple",
  Model: "iPhone 16 Pro",
  FocalLength: "24 mm",
  FNumber: 1.78,
  ExposureTime: "1/120",
  ISO: 100,
});

describe("studio expandTemplate", () => {
  test("expands all 22 templates without error and marks layers fromTemplate", () => {
    expect(FRAME_TEMPLATES).toHaveLength(22);
    for (const template of FRAME_TEMPLATES) {
      const expanded = expandTemplate(template, { photoWidth: 800, photoHeight: 600, exif: hasselbladExif });
      expect(expanded.layers.length).toBeGreaterThan(0);
      for (const layer of expanded.layers) expect(layer.fromTemplate).toBe(true);
    }
  });

  test("frame layers and canvas survive a sidecar JSON round trip", () => {
    for (const template of FRAME_TEMPLATES) {
      const { layers, canvas } = expandTemplate(template, { photoWidth: 800, photoHeight: 600, exif: hasselbladExif });
      const request = sidecarRequest({ asset_id: "photo" }, DEFAULT_ADJUSTMENTS, layers, canvas);
      const stored = JSON.parse(JSON.stringify(request));
      expect(normalizeLayers(stored.layers)).toEqual(layers);
      expect(normalizeCanvasSpec(stored.canvas)).toEqual(canvas);
    }
  });

  test("bar-id centers model/lens group and includes matched brand symbol", () => {
    const expanded = expandTemplate(findTemplate("bar-id")!, { photoWidth: 800, photoHeight: 600, exif: hasselbladExif });
    const texts = expanded.layers.filter(isTextLayer);
    const logos = expanded.layers.filter(isLogoLayer);
    expect(texts.map((l) => l.text)).toEqual(["X2D 100C", "XCD 55V"]);
    expect(logos).toHaveLength(1);
    expect(logos[0]!.brand).toBe("hasselblad");
    expect(logos[0]!.variant).toBe("symbol");
    expect(expanded.canvas.pad.bottom).toBeGreaterThan(0);
  });

  test("dual-stack falls back to solo centered anchor when brand lacks wordmark", () => {
    const expanded = expandTemplate(findTemplate("dual-stack")!, { photoWidth: 800, photoHeight: 600, exif: appleExif });
    const logos = expanded.layers.filter(isLogoLayer);
    expect(logos).toHaveLength(1);
    expect(logos[0]!.brand).toBe("apple");
    // Hasselblad has both symbol and wordmark.
    const dual = expandTemplate(findTemplate("dual-stack")!, { photoWidth: 800, photoHeight: 600, exif: hasselbladExif });
    expect(dual.layers.filter(isLogoLayer)).toHaveLength(2);
  });

  test("overlay-corners populates canvas scrim and white overlay ink", () => {
    const expanded = expandTemplate(findTemplate("overlay-corners")!, { photoWidth: 800, photoHeight: 600, exif: hasselbladExif });
    expect(expanded.canvas.scrim).toEqual({ edge: "bottom", from: "rgba(0,0,0,0)", to: "rgba(0,0,0,0.45)", height: 0.4 });
    const texts = expanded.layers.filter(isTextLayer);
    expect(texts.length).toBe(3);
    expect(texts[0]!.fill.kind === "solid" && texts[0]!.fill.color).toBe("#ffffff");
  });
});

describe("adaptive overlay ink", () => {
  const photo = { photoWidth: 800, photoHeight: 600, exif: hasselbladExif };

  test("samples all captions together and switches ink and shadow at 0.55", async () => {
    let calls = 0;
    const result = await expandWithInk(findTemplate("overlay-corners")!, photo, async (canvas, regions) => {
      calls++;
      expect(canvas.scrim?.edge).toBe("bottom");
      expect(regions).toHaveLength(3);
      expect(regions[0]!.x).toBeLessThan(0);
      expect(regions[2]!.x + regions[2]!.width).toBeGreaterThan(1);
      return [0.54, 0.55, 0.9];
    });
    expect(calls).toBe(1);
    const text = result.layers.filter(isTextLayer);
    expect(text.map((l) => l.fill.kind === "solid" && l.fill.color)).toEqual(["#ffffff", "#141414", "#141414"]);
    expect(text.map((l) => l.shadow?.color)).toEqual(["#000000", "#ffffff", "#ffffff"]);
  });

  test("declared ink, logo-only and missing EXIF need no pixel read", async () => {
    let calls = 0;
    const sample = async () => {
      calls++;
      return [];
    };
    await expandWithInk(findTemplate("bar-full")!, photo, sample);
    await expandWithInk(findTemplate("overlay-top")!, photo, sample);
    await expandWithInk(findTemplate("overlay-min")!, { ...photo, exif: {} }, sample);
    expect(calls).toBe(0);
  });

  test("an unavailable thumbnail keeps the light ink and scrim", async () => {
    const result = await expandWithInk(findTemplate("overlay-min")!, photo, async () => {
      throw new Error("offline");
    });
    expect(result.canvas.scrim?.edge).toBe("bottom");
    expect(result.layers.filter(isTextLayer)[0]!.fill).toMatchObject({ color: "#ffffff" });
  });
});
