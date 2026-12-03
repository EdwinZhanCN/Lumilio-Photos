import { describe, expect, it } from "vite-plus/test";
import { candidateFacts, differingFacts, formatFromMime } from "./candidateFacts";
import { assetFixture } from "@test/assets";

describe("candidate facts", () => {
  it("names a format from its MIME type", () => {
    expect(formatFromMime("image/jpeg")).toBe("JPEG");
    expect(formatFromMime("image/x-canon-cr2")).toBe("CR2");
    expect(formatFromMime(undefined)).toBeNull();
  });

  it("marks only the facts that differ between candidates", () => {
    const a = candidateFacts(
      {
        role: "candidate",
        file_size: 2048,
        asset: assetFixture({ width: 400, height: 300, mime_type: "image/jpeg" }),
      },
      "Family",
    );
    const b = candidateFacts(
      {
        role: "candidate",
        file_size: 4096,
        asset: assetFixture({ width: 400, height: 300, mime_type: "image/jpeg" }),
      },
      "Family",
    );
    expect([...differingFacts([a, b])]).toEqual(["size"]);
  });

  it("treats a fact the API did not provide as missing, not as zero", () => {
    const facts = candidateFacts({ role: "candidate", file_size: 0, asset: assetFixture() }, null);
    expect(facts.resolution).toBeNull();
    expect(facts.size).toBeNull();
    // Without a capture time the date is the upload time, which is always known.
    expect(facts.date).toEqual(new Date("2024-01-01T00:00:00Z"));
  });
});
