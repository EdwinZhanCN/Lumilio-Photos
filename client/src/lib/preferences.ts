// Look, theme and language preferences (plan Phase 1 step 8), kept on the device
// through the storage port and applied app-wide. The shapes follow web/'s
// (lib/theme/themePreferences.ts, lib/i18n.tsx): follow the system unless
// the user chose.
import { locale, setColorScheme, setTheme, signal } from "nsh";
import { setLocale } from "nsh/i18n";
import { look, type Look } from "lumilio-ui";
import lightTable from "../../themes/light-table.json";
import { readPreference, writePreference } from "../platform/storage";

export interface ThemePreference {
  followSystem: boolean;
  mode: "light" | "dark";
}
export type Language = "en" | "zh";
/** Map tiles and place names follow it (web/'s region preference). */
export type Region = "china" | "other";

const defaultTheme: ThemePreference = { followSystem: true, mode: "light" };

export const theme = signal<ThemePreference>(defaultTheme);
/** `null`: the system's language. */
export const language = signal<Language | null>(null);
export const region = signal<Region>("other");
/** The Repository the wall is scoped to; `null`: every Repository (web/'s browseRepositoryId). */
export const browseRepositoryId = signal<string | null>(null);
/** How often the app asks whether the Server answers (web/'s healthCheckIntervalMs), 1–50 s. */
export const DEFAULT_HEALTH_CHECK_MS = 30_000;
export const healthCheckIntervalMs = signal(DEFAULT_HEALTH_CHECK_MS);
const clampHealthInterval = (value: unknown) => (typeof value === "number" && Number.isFinite(value) ? Math.max(1000, Math.min(50_000, value)) : DEFAULT_HEALTH_CHECK_MS);

/** The language shown: the chosen one, or the system's when it is Chinese. */
export const effectiveLanguage = (): Language => language() ?? (locale().toLowerCase().startsWith("zh") ? "zh" : "en");

function normalizeTheme(value: unknown): ThemePreference {
  const v = value as Partial<ThemePreference> | null;
  return {
    followSystem: typeof v?.followSystem === "boolean" ? v.followSystem : defaultTheme.followSystem,
    mode: v?.mode === "dark" || v?.mode === "light" ? v.mode : defaultTheme.mode,
  };
}
const normalizeLanguage = (value: unknown): Language | null => (value === "en" || value === "zh" ? value : null);

// Surfaces that are dark whatever the theme (web/'s ThemeScope "dark": the
// viewer, with its menus, popovers and dialogs). nsh's appearance is the
// app's, not a subtree's, so such a surface holds it dark while it covers
// the app (holdDarkScheme) and the theme comes back once none does.
const darkHolds = new Set<symbol>();
const applyScheme = () => setColorScheme(darkHolds.size > 0 ? "dark" : theme().followSystem ? "system" : theme().mode);

/** Shows the app dark until the returned release is called (each release once). */
export function holdDarkScheme(): () => void {
  const hold = Symbol("dark");
  darkHolds.add(hold);
  applyScheme();
  return () => {
    if (darkHolds.delete(hold)) applyScheme();
  };
}

/** Lumi's theme is the app's own, theme.json; Light Table's replaces it. */
const applyLook = () => setTheme(look() === "light-table" ? lightTable : null);

function apply() {
  applyLook();
  applyScheme();
  setLocale(language());
}

/** Reads and applies the saved preferences; call once before the first screen. */
export async function loadPreferences() {
  look.set((await readPreference<unknown>("look", "lumi")) === "light-table" ? "light-table" : "lumi");
  theme.set(normalizeTheme(await readPreference<unknown>("theme", defaultTheme)));
  language.set(normalizeLanguage(await readPreference<unknown>("language", null)));
  const savedRegion = await readPreference<unknown>("region", "other");
  region.set(savedRegion === "china" ? "china" : "other");
  const scope = await readPreference<unknown>("browseRepositoryId", null);
  browseRepositoryId.set(typeof scope === "string" && scope.trim() ? scope.trim() : null);
  healthCheckIntervalMs.set(clampHealthInterval(await readPreference<unknown>("healthCheckIntervalMs", DEFAULT_HEALTH_CHECK_MS)));
  apply();
}

export async function setThemePreference(next: ThemePreference) {
  theme.set(normalizeTheme(next));
  apply();
  await writePreference("theme", theme());
}

export async function setLookPreference(next: Look) {
  look.set(next);
  applyLook();
  await writePreference("look", next);
}

export async function setLanguagePreference(next: Language | null) {
  language.set(next);
  apply();
  await writePreference("language", next);
}

export async function setRegionPreference(next: Region) {
  region.set(next);
  await writePreference("region", next);
}

export async function setBrowseRepositoryId(next: string | null) {
  const normalized = next?.trim() || null;
  browseRepositoryId.set(normalized);
  await writePreference("browseRepositoryId", normalized);
}

export async function setHealthCheckInterval(next: number) {
  healthCheckIntervalMs.set(clampHealthInterval(next));
  await writePreference("healthCheckIntervalMs", healthCheckIntervalMs());
}
