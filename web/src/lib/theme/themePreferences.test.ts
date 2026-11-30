import { describe, expect, it } from "vite-plus/test";
import {
  DEFAULT_THEME_PREFERENCES,
  normalizeThemePreferences,
  parseLegacyThemeMode,
  resolveActiveThemeMode,
} from "./themePreferences";

describe("normalizeThemePreferences", () => {
  it("falls back for anything that is not an object", () => {
    expect(normalizeThemePreferences(undefined)).toEqual(DEFAULT_THEME_PREFERENCES);
    expect(normalizeThemePreferences("dark")).toEqual(DEFAULT_THEME_PREFERENCES);
  });

  it("keeps the current two-field shape and ignores extra fields", () => {
    expect(
      normalizeThemePreferences(
        { followSystem: false, mode: "dark", surprise: 1 },
        undefined,
        "light",
      ),
    ).toEqual({ followSystem: false, mode: "dark" });
  });

  it("keeps a v2 shape whose themes are the product defaults", () => {
    expect(
      normalizeThemePreferences({
        followSystem: false,
        mode: "dark",
        themes: { light: "lumilio", dark: "lumilio-dark" },
      }),
    ).toEqual({ followSystem: false, mode: "dark" });
  });

  it("falls back to follow-system when the stored light theme was a stock theme", () => {
    expect(
      normalizeThemePreferences(
        {
          followSystem: false,
          mode: "light",
          themes: { light: "cupcake", dark: "lumilio-dark" },
        },
        undefined,
        "dark",
      ),
    ).toEqual({ followSystem: true, mode: "light" });
  });

  it("falls back to follow-system when the stored dark theme was a stock theme", () => {
    expect(
      normalizeThemePreferences({
        followSystem: false,
        mode: "dark",
        themes: { light: "lumilio", dark: "dracula" },
      }),
    ).toEqual({ followSystem: true, mode: "dark" });
  });

  it("uses the system mode when a stock-theme preference stored no valid mode", () => {
    expect(
      normalizeThemePreferences({ themes: { light: "nord", dark: "nord" } }, undefined, "dark"),
    ).toEqual({ followSystem: true, mode: "dark" });
  });

  it("treats a manual mode without followSystem as a manual choice", () => {
    expect(normalizeThemePreferences({ mode: "dark" })).toEqual({
      followSystem: false,
      mode: "dark",
    });
  });
});

describe("resolveActiveThemeMode", () => {
  it("uses the system mode only while following the system", () => {
    expect(resolveActiveThemeMode({ followSystem: true, mode: "light" }, "dark")).toBe("dark");
    expect(resolveActiveThemeMode({ followSystem: false, mode: "light" }, "dark")).toBe("light");
  });
});

describe("parseLegacyThemeMode", () => {
  it("reads a bare mode and the wrapped legacy shapes", () => {
    expect(parseLegacyThemeMode("dark")).toBe("dark");
    expect(parseLegacyThemeMode('{"data":"light"}')).toBe("light");
    expect(parseLegacyThemeMode('{"theme":"dark"}')).toBe("dark");
    expect(parseLegacyThemeMode("nope")).toBeNull();
  });
});
