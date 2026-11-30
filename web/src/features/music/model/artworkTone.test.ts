import { describe, expect, it } from "vite-plus/test";
import {
  MIN_CONTRAST,
  averageColor,
  contrastAgainstWhite,
  guardArtworkColor,
  relativeLuminance,
  withScrim,
} from "./artworkTone";

describe("artwork contrast guard", () => {
  it("measures luminance and contrast against white", () => {
    expect(relativeLuminance([0, 0, 0])).toBe(0);
    expect(relativeLuminance([255, 255, 255])).toBeCloseTo(1, 5);
    expect(contrastAgainstWhite([255, 255, 255])).toBeCloseTo(1, 5);
    expect(contrastAgainstWhite([0, 0, 0])).toBeCloseTo(21, 5);
  });

  it("paints a dark colour as it is", () => {
    const surface = guardArtworkColor([30, 40, 90]);
    expect(surface.color).toEqual([30, 40, 90]);
    expect(surface.scrim).toBe(false);
    expect(surface.contrast).toBeGreaterThanOrEqual(MIN_CONTRAST);
  });

  it("lays the scrim over a colour that is too light but can be rescued", () => {
    const rgb = [150, 150, 150] as const;
    expect(contrastAgainstWhite(rgb)).toBeLessThan(MIN_CONTRAST);
    const surface = guardArtworkColor(rgb);
    expect(surface.color).toEqual(rgb);
    expect(surface.scrim).toBe(true);
    expect(surface.contrast).toBeGreaterThanOrEqual(MIN_CONTRAST);
    expect(surface.contrast).toBeCloseTo(contrastAgainstWhite(withScrim(rgb)), 5);
  });

  it("drops the tint when even the scrim cannot carry light text", () => {
    const surface = guardArtworkColor([250, 245, 240]);
    expect(surface.color).toBeNull();
    expect(surface.scrim).toBe(false);
    expect(surface.contrast).toBeGreaterThanOrEqual(MIN_CONTRAST);
  });

  it("accepts a colour exactly at the threshold without a scrim", () => {
    // Find the grey whose contrast is closest to, but not below, the threshold.
    let grey = 0;
    for (let v = 0; v <= 255; v++) {
      if (contrastAgainstWhite([v, v, v]) >= MIN_CONTRAST) grey = v;
    }
    expect(guardArtworkColor([grey, grey, grey]).scrim).toBe(false);
    expect(guardArtworkColor([grey + 1, grey + 1, grey + 1]).scrim).toBe(true);
  });

  it("averages opaque pixels and ignores transparent ones", () => {
    const data = [255, 0, 0, 255, 0, 0, 255, 255, 9, 9, 9, 0];
    expect(averageColor(data)).toEqual([128, 0, 128]);
    expect(averageColor([1, 2, 3, 0])).toBeNull();
  });
});
