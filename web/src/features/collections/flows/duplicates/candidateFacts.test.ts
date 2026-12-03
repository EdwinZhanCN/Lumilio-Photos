import { describe, expect, it } from "vite-plus/test";
import { candidateFacts, differingFacts, formatFromMime } from "./candidateFacts";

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
        asset: { width: 400, height: 300, mime_type: "image/jpeg" },
      },
      "Family",
    );
    const b = candidateFacts(
      {
        role: "candidate",
        file_size: 4096,
        asset: { width: 400, height: 300, mime_type: "image/jpeg" },
      },
      "Family",
    );
    expect([...differingFacts([a, b])]).toEqual(["size"]);
  });

  it("treats a fact the API did not provide as missing, not as zero", () => {
    const facts = candidateFacts({ role: "candidate", file_size: 0, asset: {} }, null);
    expect(facts.resolution).toBeNull();
    expect(facts.size).toBeNull();
    expect(facts.date).toBeNull();
  });
});
