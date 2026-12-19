// Copied from web/ (contract 1).
import { describe, expect, test as it } from "nsh/test";
import { formatSpeciesScore, getSpeciesScorePercent, parseSpeciesPrediction } from "./fieldGuide";

describe("field guide species label parsing", () => {
  it("uses common name when the eighth taxonomy slot is present", () => {
    const parsed = parseSpeciesPrediction({
      label:
        "Animalia / Chordata / Mammalia / Artiodactyla / Cervidae / Rucervus / duvaucelii / Barasingha",
      score: 0.94,
    });

    expect(parsed?.displayName).toBe("Barasingha");
    expect(parsed?.commonName).toBe("Barasingha");
    expect(parsed?.scientificName).toBe("Rucervus duvaucelii");
    expect(parsed?.taxonomy.kingdom).toBe("Animalia");
    expect(parsed?.taxonomy.species).toBe("Rucervus duvaucelii");
  });

  it("falls back to scientific name and ignores placeholder slots", () => {
    const parsed = parseSpeciesPrediction({
      label: "Animalia / * / * / Artiodactyla / * / Rucervus / duvaucelii / *",
      score: 0.88,
    });

    expect(parsed?.displayName).toBe("Rucervus duvaucelii");
    expect(parsed?.taxonomy.phylum).toBeUndefined();
    expect(parsed?.taxonomy.order).toBe("Artiodactyla");
    expect(parsed?.taxonomy.family).toBeUndefined();
  });

  it("formats SigLIP-style scores for labels and progress bars", () => {
    expect(formatSpeciesScore(0.9412)).toBe("0.94");
    // toBeCloseTo is not in nsh/test: the same check at its default precision.
    expect(Math.abs(getSpeciesScorePercent(0.9412) - 94.12) < 0.005).toBe(true);
    expect(getSpeciesScorePercent(120)).toBe(100);
  });
});
