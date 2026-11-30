import { useI18n } from "@/lib/i18n.tsx";
import { usePreference } from "../../state/preferences";
import { useResolvedThemeMode, useThemePreference } from "@/lib/theme";
import { LanguagesIcon, MapPinIcon, PaletteIcon } from "lucide-react";
import { SettingsGroup, SettingsRow } from "../../components/SettingsGroup";
import { SettingsDropdown } from "../../components/SettingsDropdown";

type ThemeChoice = "light" | "dark" | "system";

export default function AppearanceTab() {
  const { t } = useI18n();

  const [language, setLanguage] = usePreference("language");
  const [region, setRegion] = usePreference("region");
  const [theme, setTheme] = useThemePreference();
  const resolvedThemeMode = useResolvedThemeMode();

  const themeChoice: ThemeChoice = theme.followSystem ? "system" : theme.mode;

  const onChangeTheme = (next: ThemeChoice) => {
    if (next === "system") {
      setTheme({ followSystem: true, mode: resolvedThemeMode });
      return;
    }
    setTheme({ followSystem: false, mode: next });
  };

  return (
    <div className="w-full space-y-8 lg:space-y-10">
      <SettingsGroup
        title={t("settings.appearance", { defaultValue: "Appearance" })}
        description={t(
          "settings.appearanceSettings.description",
          "Theme, language, and region for this device.",
        )}
      >
        <SettingsRow
          htmlFor="ui-theme"
          icon={<PaletteIcon className="size-4" />}
          iconColor="bg-primary text-primary-content"
          label={t("settings.appearanceSettings.theme.label", "Theme")}
          control={
            <SettingsDropdown
              id="ui-theme"
              value={themeChoice}
              options={[
                {
                  value: "light" as const,
                  label: t("settings.appearanceSettings.theme.light", "Light"),
                },
                {
                  value: "dark" as const,
                  label: t("settings.appearanceSettings.theme.dark", "Dark"),
                },
                {
                  value: "system" as const,
                  label: t("settings.appearanceSettings.theme.system", "System"),
                },
              ]}
              onChange={onChangeTheme}
              ariaLabel={t("settings.appearanceSettings.theme.label", "Theme")}
              className="w-32"
            />
          }
        />
        <SettingsRow
          htmlFor="ui-language"
          icon={<LanguagesIcon className="size-4" />}
          iconColor="bg-info text-info-content"
          label={t("settings.language")}
          control={
            <SettingsDropdown
              id="ui-language"
              value={language}
              options={[
                { value: "en", label: "English" },
                { value: "zh", label: "中文" },
              ]}
              onChange={(nextLanguage) => setLanguage(nextLanguage)}
              ariaLabel={t("settings.language")}
              className="w-32"
            />
          }
        />
        <SettingsRow
          htmlFor="ui-region"
          icon={<MapPinIcon className="size-4" />}
          iconColor="bg-success text-success-content"
          label={t("settings.region")}
          control={
            <SettingsDropdown
              id="ui-region"
              value={region}
              options={[
                { value: "china", label: t("settings.regionOptions.china") },
                { value: "other", label: t("settings.regionOptions.other") },
              ]}
              onChange={(nextRegion) => setRegion(nextRegion)}
              ariaLabel={t("settings.region")}
              className="w-32"
            />
          }
        />
      </SettingsGroup>
    </div>
  );
}
