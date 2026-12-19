import { expect, test } from "nsh/test";
import { FONT_FACE_SOURCES } from "./fontFaces";
import { containsHan, findFont, resolveFontFamily, resolveFontWeight, STUDIO_FONTS } from "./fonts";

test("every weight a family claims has a bundled face, and no face is unclaimed", () => {
  for (const font of STUDIO_FONTS) {
    for (const weight of font.weights) expect(FONT_FACE_SOURCES.some((face) => face.family === font.family && face.weight === weight && face.style === "normal")).toBe(true);
    expect(FONT_FACE_SOURCES.some((face) => face.family === font.family && face.style === "italic")).toBe(font.hasItalic);
  }
  for (const face of FONT_FACE_SOURCES) expect(findFont(face.family)!.weights.includes(face.weight)).toBe(true);
  expect(STUDIO_FONTS.length).toBe(7);
});

test("a weight snaps to the nearest shipped one, and Han text goes to the CJK family", () => {
  expect(resolveFontWeight("Inter", 600)).toBe(500);
  expect(resolveFontWeight("Plus Jakarta Sans", 800)).toBe(800);
  expect(resolveFontWeight("Caveat", 300)).toBe(400);
  expect(containsHan("海滩")).toBe(true);
  expect(resolveFontFamily("Outfit", "Beach 海滩")).toBe("Noto Sans SC");
  expect(resolveFontFamily("Outfit", "Beach")).toBe("Outfit");
  expect(resolveFontFamily("Unknown", "x")).toBe("Plus Jakarta Sans");
});
