import { parseJSON } from "@/lib/settings/storage";

export type ThemeMode = "light" | "dark";

/** The two themes. `data-theme` on `<html>` is always one of these. */
export interface ThemePreferences {
  followSystem: boolean;
  mode: ThemeMode;
}

export const DEFAULT_THEME_PREFERENCES: ThemePreferences = {
  followSystem: true,
  mode: "light",
};

/** Theme names the retired theme gallery shipped as the product defaults. */
const LEGACY_DEFAULT_LIGHT_THEME = "lumilio";
const LEGACY_DEFAULT_DARK_THEME = "lumilio-dark";

export function isThemeMode(value: unknown): value is ThemeMode {
  return value === "light" || value === "dark";
}

export function getSystemThemeMode(): ThemeMode {
  if (typeof window === "undefined" || typeof window.matchMedia !== "function") {
    return "light";
  }

  return window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
}

/**
 * Reads a stored theme preference of any past shape.
 *
 * Extra fields are ignored. A stored shape that carried a `themes` pair
 * (the retired theme gallery) keeps its choice only while both entries are
 * the product defaults, `lumilio` and `lumilio-dark`; any other stock theme
 * falls back to follow-system, keeping the stored mode when it is valid and
 * the system mode otherwise.
 */
export function normalizeThemePreferences(
  candidate: unknown,
  fallback: ThemePreferences = DEFAULT_THEME_PREFERENCES,
  systemThemeMode: ThemeMode = getSystemThemeMode(),
): ThemePreferences {
  if (typeof candidate !== "object" || candidate === null) {
    return { followSystem: fallback.followSystem, mode: fallback.mode };
  }

  const stored = candidate as {
    followSystem?: unknown;
    mode?: unknown;
    themes?: unknown;
  };
  const mode = isThemeMode(stored.mode) ? stored.mode : undefined;

  if (typeof stored.themes === "object" && stored.themes !== null) {
    const themes = stored.themes as { light?: unknown; dark?: unknown };
    const customLight = themes.light !== undefined && themes.light !== LEGACY_DEFAULT_LIGHT_THEME;
    const customDark = themes.dark !== undefined && themes.dark !== LEGACY_DEFAULT_DARK_THEME;
    if (customLight || customDark) {
      return { followSystem: true, mode: mode ?? systemThemeMode };
    }
  }

  const hasLegacyManualPreference = "mode" in stored || "themes" in stored;

  return {
    followSystem:
      typeof stored.followSystem === "boolean"
        ? stored.followSystem
        : hasLegacyManualPreference
          ? false
          : fallback.followSystem,
    mode: mode ?? fallback.mode,
  };
}

export function resolveActiveThemeMode(
  preferences: ThemePreferences,
  systemThemeMode: ThemeMode = getSystemThemeMode(),
): ThemeMode {
  return preferences.followSystem ? systemThemeMode : preferences.mode;
}

export function applyThemePreferencesToDocument(
  preferences: ThemePreferences,
  systemThemeMode: ThemeMode = getSystemThemeMode(),
): void {
  if (typeof document === "undefined") {
    return;
  }

  document.documentElement.dataset.theme = resolveActiveThemeMode(preferences, systemThemeMode);
}

export function parseLegacyThemeMode(raw: string | null): ThemeMode | null {
  if (!raw) {
    return null;
  }

  if (isThemeMode(raw)) {
    return raw;
  }

  const parsed = parseJSON(raw);
  if (isThemeMode(parsed)) {
    return parsed;
  }

  if (typeof parsed !== "object" || parsed === null) {
    return null;
  }

  const maybeLegacy = parsed as {
    data?: unknown;
    theme?: unknown;
  };

  if (isThemeMode(maybeLegacy.data)) {
    return maybeLegacy.data;
  }

  if (isThemeMode(maybeLegacy.theme)) {
    return maybeLegacy.theme;
  }

  return null;
}
