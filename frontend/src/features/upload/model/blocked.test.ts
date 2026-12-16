import { describe, expect, test as it } from "nsh/test";
import type { RepositoryOption } from "../../repositories";
import { blockedReasonFor } from "./blocked";

const target = (allowed: boolean, reasons: string[] = []): RepositoryOption => ({
  entityType: "repository",
  id: "repo-1",
  rawName: "Family",
  role: "primary",
  read: { allowed: true, reasons: [] },
  upload: { allowed, reasons },
});

describe("blockedReasonFor", () => {
  it("lets an eligible target through", () => {
    expect(blockedReasonFor({ online: true, target: target(true) })).toBeUndefined();
  });

  it("reports offline before anything else", () => {
    expect(blockedReasonFor({ online: false, target: target(true) })).toBe("offline");
  });

  it("separates low space and a paused Repository from other refusals", () => {
    expect(blockedReasonFor({ online: true, target: target(false, ["low_space"]) })).toBe(
      "low_space",
    );
    expect(blockedReasonFor({ online: true, target: target(false, ["paused"]) })).toBe("low_space");
    expect(blockedReasonFor({ online: true, target: target(false, ["offline"]) })).toBe(
      "unavailable",
    );
  });

  it("treats a missing target as unavailable", () => {
    expect(blockedReasonFor({ online: true, target: undefined })).toBe("unavailable");
  });
});
