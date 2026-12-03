import { describe, expect, it } from "vite-plus/test";
import { storageDiagnosticFixture, storageLocationFixture } from "@test/storage";
import {
  getStorageEntityDisplayName,
  normalizeStorageViewLocations,
  normalizeStorageDiagnosticsResponse,
} from "./storageEntities";

const translate = (key: string) => key;

describe("storage entity presentation", () => {
  it("uses semantic identity for system-owned names and preserves ordinary names", () => {
    expect(
      getStorageEntityDisplayName(
        {
          entityType: "storage_location",
          kind: "default",
          rawName: "legacy default name",
          path: "/storage",
        },
        translate,
      ),
    ).toBe("productTerms.defaultStorageLocation");
    expect(
      getStorageEntityDisplayName(
        {
          entityType: "repository",
          role: "primary",
          rawName: "legacy primary name",
          path: "/storage/primary",
        },
        translate,
      ),
    ).toBe("productTerms.primaryRepository");
    expect(
      getStorageEntityDisplayName(
        {
          entityType: "repository",
          role: "regular",
          rawName: "Family Archive",
          path: "/storage/family",
        },
        translate,
      ),
    ).toBe("Family Archive");
  });

  it("normalizes every storage API shape into the same discriminated model", () => {
    const storageLocations = normalizeStorageViewLocations({
      observed_at: "2026-09-19T00:00:00Z",
      capacity_groups: [],
      repositories: [],
      storage_locations: [
        storageLocationFixture({ id: "root-1", kind: "default", name: "legacy default name" }),
      ],
    });
    const diagnostics = normalizeStorageDiagnosticsResponse({
      generated_at: "2026-09-19T00:00:00Z",
      items: [
        storageDiagnosticFixture({
          target_type: "repository",
          target_id: "repo-1",
          role: "primary",
          name: "legacy primary name",
          path: "/storage/primary",
        }),
      ],
    });

    expect(storageLocations.storage_locations?.[0]).toMatchObject({
      entityType: "storage_location",
      kind: "default",
      rawName: "legacy default name",
    });
    expect(diagnostics.items?.[0]).toMatchObject({
      entityType: "repository",
      role: "primary",
      rawName: "legacy primary name",
    });
  });
});
