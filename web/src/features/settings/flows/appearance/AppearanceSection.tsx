import { SegmentedControl, Select } from "@lumilio/ui";
import { LedgerPage, PageHeader, Section } from "@/components/page";
import { Group, Row } from "@/components/ledger";
import { useI18n } from "@/lib/i18n.tsx";
import { useResolvedThemeMode, useThemePreference } from "@/lib/theme";
import { usePreference } from "../../state/preferences";

type ThemeChoice = "light" | "dark" | "system";

/** Settings, Appearance: theme, language, and region for this device. */
export default function AppearanceSection() {
  const { t } = useI18n();
  const [language, setLanguage] = usePreference("language");
  const [region, setRegion] = usePreference("region");
  const [theme, setTheme] = useThemePreference();
  const resolvedThemeMode = useResolvedThemeMode();

  const themeChoice: ThemeChoice = theme.followSystem ? "system" : theme.mode;

  const onChangeTheme = (next: string) => {
    if (next === "system") {
      setTheme({ followSystem: true, mode: resolvedThemeMode });
      return;
    }
    setTheme({ followSystem: false, mode: next === "dark" ? "dark" : "light" });
  };

  const themeLabel = t("settings.appearanceSettings.theme.label", "Theme");
  const languageLabel = t("settings.language", "Language");
  const regionLabel = t("settings.region", "Region");

  return (
    <LedgerPage header={<PageHeader title={t("settings.nav.appearance", "Appearance")} />}>
      <Section
        label={t("settings.appearanceSettings.sectionTitle", "This device")}
        description={t(
          "settings.appearanceSettings.description",
          "Theme, language, and region for this device.",
        )}
      >
        <Group>
          <Row
            name={themeLabel}
            action={
              <SegmentedControl
                aria-label={themeLabel}
                value={themeChoice}
                onValueChange={onChangeTheme}
                options={[
                  { value: "light", label: t("settings.appearanceSettings.theme.light", "Light") },
                  { value: "dark", label: t("settings.appearanceSettings.theme.dark", "Dark") },
                  {
                    value: "system",
                    label: t("settings.appearanceSettings.theme.system", "System"),
                  },
                ]}
              />
            }
          />
          <Row
            name={languageLabel}
            action={
              <SegmentedControl
                aria-label={languageLabel}
                value={language}
                onValueChange={(next) => setLanguage(next === "zh" ? "zh" : "en")}
                options={[
                  { value: "en", label: "English" },
                  { value: "zh", label: "中文" },
                ]}
              />
            }
          />
          <Row
            name={regionLabel}
            action={
              <Select
                aria-label={regionLabel}
                className="w-40 sm:w-56"
                value={region}
                onValueChange={(next) => setRegion(next === "china" ? "china" : "other")}
                options={[
                  { value: "china", label: t("settings.regionOptions.china", "China Mainland") },
                  {
                    value: "other",
                    label: t("settings.regionOptions.other", "Other country and region"),
                  },
                ]}
              />
            }
          />
        </Group>
      </Section>
    </LedgerPage>
  );
}
