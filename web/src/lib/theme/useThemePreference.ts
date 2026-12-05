import { usePreference } from "@/lib/preferences/preferences";
import type { ThemePreferences } from "./themePreferences";

export function useThemePreference(): [ThemePreferences, (value: ThemePreferences) => void] {
  return usePreference("theme");
}
