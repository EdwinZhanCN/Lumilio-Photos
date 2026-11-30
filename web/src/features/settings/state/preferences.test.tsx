import { beforeEach, describe, expect, it } from "vite-plus/test";
import { PREFERENCES_STORAGE_KEY, PREFERENCES_STORAGE_VERSION } from "@/lib/settings/registry";
import {
  DEFAULT_PREFERENCES,
  usePreferencesStore as useSharedPreferencesStore,
} from "@/lib/preferences/preferences";
import { usePreferencesStore } from "./preferences";

describe("persisted preferences", () => {
  beforeEach(() => {
    localStorage.clear();
    usePreferencesStore.setState({ ...DEFAULT_PREFERENCES });
  });

  it("preserves the Settings export and localStorage envelope", () => {
    expect(usePreferencesStore).toBe(useSharedPreferencesStore);

    usePreferencesStore.getState().setPreference("region", "china");
    usePreferencesStore.getState().setPreference("workingRepositoryId", "repository-a");
    usePreferencesStore.getState().setPreference("browseRepositoryId", "repository-b");

    const persisted = JSON.parse(localStorage.getItem(PREFERENCES_STORAGE_KEY) ?? "null") as {
      state: Record<string, unknown>;
      version: number;
    } | null;

    expect(persisted?.version).toBe(PREFERENCES_STORAGE_VERSION);
    expect(persisted?.state).toMatchObject({
      region: "china",
      workingRepositoryId: "repository-a",
      browseRepositoryId: "repository-b",
    });
    expect(Object.keys(persisted?.state ?? {}).sort()).toEqual(
      [
        "assetPage",
        "browseRepositoryId",
        "healthCheckIntervalMs",
        "language",
        "region",
        "theme",
        "workingRepositoryId",
      ].sort(),
    );
  });

  it("migrates a v2 envelope: keeps other fields and reduces the theme to two themes", async () => {
    localStorage.setItem(
      PREFERENCES_STORAGE_KEY,
      JSON.stringify({
        version: 2,
        state: {
          region: "china",
          theme: {
            followSystem: false,
            mode: "dark",
            themes: { light: "cupcake", dark: "lumilio-dark" },
          },
        },
      }),
    );

    await usePreferencesStore.persist.rehydrate();

    const state = usePreferencesStore.getState();
    expect(state.region).toBe("china");
    expect(state.theme).toEqual({ followSystem: true, mode: "dark" });
  });

  it("migrates a v2 envelope that still used the product themes", async () => {
    localStorage.setItem(
      PREFERENCES_STORAGE_KEY,
      JSON.stringify({
        version: 2,
        state: {
          theme: {
            followSystem: false,
            mode: "dark",
            themes: { light: "lumilio", dark: "lumilio-dark" },
          },
        },
      }),
    );

    await usePreferencesStore.persist.rehydrate();

    expect(usePreferencesStore.getState().theme).toEqual({ followSystem: false, mode: "dark" });
  });
});
