// Its hex colours are image content colours (contract 6): asserting brand ink overrides.
import { describe, expect, test } from "nsh/test";
import { allBrands, collectExportLogos, findBrand, logoKey, matchBrand, pickVariant, resolveLogoColor } from "./logoRegistry";
import { LOGO_SVGS } from "./logoAssets.generated";
import { createLogoLayer, createTextLayer } from "./layers";

describe("studio logoRegistry", () => {
  test("bundles all 14 brands and valid SVGs with viewBoxes", () => {
    const brands = allBrands();
    expect(brands).toHaveLength(14);
    for (const brand of brands) {
      for (const variant of brand.variants) {
        const svg = LOGO_SVGS[variant.file];
        expect(svg).toContain("<svg");
        expect(svg).toMatch(/viewBox=/i);
      }
    }
  });

  test("matches Pentax before Ricoh when Ricoh builds Pentax bodies", () => {
    expect(matchBrand("RICOH IMAGING COMPANY, LTD.", "PENTAX K-3 Mark III")?.id).toBe("pentax");
    expect(matchBrand("RICOH IMAGING COMPANY, LTD.", "GR IIIx")?.id).toBe("ricoh");
    expect(matchBrand("FUJIFILM", "X-T5")?.id).toBe("fujifilm");
    expect(matchBrand("Unknown", "Generic")?.id).toBeUndefined();
  });

  test("picks strict variants and resolves colors cleanly", () => {
    const hasselblad = findBrand("hasselblad")!;
    expect(pickVariant(hasselblad, { variantId: "wordmark", strict: true })?.id).toBe("wordmark");
    const canon = findBrand("canon")!;
    expect(pickVariant(canon, { variantId: "symbol", strict: true })).toBeNull();
    expect(pickVariant(canon, { variantId: "symbol", strict: false })?.id).toBe("wordmark");

    const leica = pickVariant(findBrand("leica"), { variantId: "symbol" })!;
    expect(resolveLogoColor(leica, "#ffffff", "#ff0000")).toBeNull();

    const canonMark = pickVariant(canon, { variantId: "wordmark" })!;
    expect(resolveLogoColor(canonMark, "#1a1a1a", null)).toBe("#cc0011");
    expect(resolveLogoColor(canonMark, "#b08d4c", null)).toBe("#b08d4c");
    expect(logoKey("canon", "wordmark", null)).toBe("canon:wordmark:original");
  });

  test("collects unique export logo assets from layers", () => {
    const logos = collectExportLogos([
      createTextLayer({ text: "hi" }),
      createLogoLayer("apple", "symbol", { color: "#ffffff" }),
      createLogoLayer("apple", "symbol", { color: "#ffffff" }),
    ]);
    expect(logos).toHaveLength(1);
    expect(logos[0]!.key).toBe("apple:symbol:#ffffff");
    expect(logos[0]!.svg).toContain("viewBox=");
  });
});
