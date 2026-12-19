import { describe, expect, test } from "nsh/test";
import { captureDate, extractFrameExif, formatExifLine, hasSufficientExif, resolveTextTokens } from "./frameExif";

describe("studio frameExif", () => {
  test("extracts, formats, and checks sufficiency from raw EXIF", () => {
    const exif = extractFrameExif({
      Make: "Canon",
      Model: "Canon EOS R5",
      LensModel: "RF 50mm F1.2 L USM",
      FocalLength: "50.0 mm",
      FNumber: 1.2,
      ExposureTime: "1/500",
      ISO: 200,
      DateTimeOriginal: "2026:05:12 14:30:00",
    });

    expect(exif).toEqual({
      make: "Canon",
      model: "Canon EOS R5",
      lensModel: "RF 50mm F1.2 L USM",
      focalLength: "50mm",
      aperture: "f/1.2",
      shutter: "1/500s",
      iso: "ISO 200",
      dateTime: "2026-05-12 14:30:00",
    });
    expect(hasSufficientExif(exif)).toBe(true);
    expect(captureDate(exif)).toBe("2026.05.12");
    expect(formatExifLine(exif, ["focal", "aperture", "shutter", "iso"])).toBe("50mm   |   f/1.2   |   1/500s   |   ISO 200");
    expect(formatExifLine(exif, ["aperture", "iso"], { labeled: true })).toBe("Aperture | f/1.2       ISO | 200");
    expect(resolveTextTokens("{camera_model} · {date}", exif)).toBe("Canon EOS R5 · 2026.05.12");
  });

  test("rejects missing camera identity or zero shooting parameters", () => {
    expect(hasSufficientExif(extractFrameExif({}))).toBe(false);
    expect(hasSufficientExif(extractFrameExif({ Make: "Sony" }))).toBe(false);
    expect(hasSufficientExif(extractFrameExif({ ISO: 100 }))).toBe(false);
  });
});
