import { afterEach, describe, expect, it } from "vite-plus/test";
import { applyThemePreferencesToDocument } from "./themePreferences";

describe("applyThemePreferencesToDocument", () => {
  afterEach(() => {
    delete document.documentElement.dataset.theme;
  });

  it("writes only light or dark to data-theme", () => {
    applyThemePreferencesToDocument({ followSystem: false, mode: "dark" }, "light");
    expect(document.documentElement.dataset.theme).toBe("dark");

    applyThemePreferencesToDocument({ followSystem: false, mode: "light" }, "dark");
    expect(document.documentElement.dataset.theme).toBe("light");
  });

  it("follows the system mode when asked to", () => {
    applyThemePreferencesToDocument({ followSystem: true, mode: "light" }, "dark");
    expect(document.documentElement.dataset.theme).toBe("dark");
  });
});
