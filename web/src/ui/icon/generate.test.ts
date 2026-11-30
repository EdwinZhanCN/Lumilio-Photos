import { describe, expect, it } from "vitest";
import { renderIcons } from "./generate";
import { iconSource } from "./source/icons";

const sources = import.meta.glob<string>("./icons.generated.tsx", {
  query: "?raw",
  import: "default",
  eager: true,
});
const generated = sources["./icons.generated.tsx"];

describe("tier-one icon generation", () => {
  it("keeps icons.generated.tsx fresh against the source", () => {
    expect(generated, "run `node src/ui/icon/generate.ts` and `vp fmt`").toBe(renderIcons());
  });

  it("draws every part on a plane with path data of at most two decimals", () => {
    for (const [name, parts] of Object.entries(iconSource)) {
      expect(parts.length, name).toBeGreaterThan(0);
      for (const part of parts) {
        expect(["body", "front", "mark", "rim"], name).toContain(part.plane);
        expect(part.d, name).not.toMatch(/\d\.\d{3}/);
        expect(part.d, name).not.toMatch(/NaN|undefined/);
      }
    }
  });
});
