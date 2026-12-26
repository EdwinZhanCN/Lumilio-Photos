// Settings, Appearance: look, theme, language and region for this device
// (mirrors web/src/features/settings/flows/appearance/AppearanceSection.tsx).
import { colorScheme, View } from "nsh";
import { t } from "nsh/i18n";
import { look } from "lumilio-ui";
import { SegmentedControl, Select } from "lumilio-ui/controls";
import { LedgerPage, PageHeader, Section } from "../../components/page";
import { Group, Row } from "../../components/ledger";
import { effectiveLanguage, region, setLanguagePreference, setLookPreference, setRegionPreference, setThemePreference, theme, type Language } from "../../lib/preferences";

export function AppearanceSection() {
  // Read where shown: a component body runs once.
  const themeChoice = () => (theme().followSystem ? "system" : theme().mode);
  return (
    <LedgerPage header={<PageHeader title={t("settings.nav.appearance")} />}>
      <Section label={t("settings.appearanceSettings.sectionTitle")} description={t("settings.appearanceSettings.description")}>
        <Group>
          <Row
            name={t("settings.appearanceSettings.look.label")}
            action={
              <SegmentedControl
                size="md"
                label={t("settings.appearanceSettings.look.label")}
                value={look()}
                options={[
                  { value: "lumi", title: t("settings.appearanceSettings.look.lumi") },
                  { value: "light-table", title: t("settings.appearanceSettings.look.lightTable") },
                ]}
                onChange={(next) => void setLookPreference(next === "light-table" ? "light-table" : "lumi")}
              />
            }
          />
          <Row
            name={t("settings.appearanceSettings.theme.label")}
            action={
              <SegmentedControl
                size="md"
                label={t("settings.appearanceSettings.theme.label")}
                value={themeChoice()}
                options={[
                  { value: "light", title: t("settings.appearanceSettings.theme.light") },
                  { value: "dark", title: t("settings.appearanceSettings.theme.dark") },
                  { value: "system", title: t("settings.appearanceSettings.theme.system") },
                ]}
                onChange={(next) => void setThemePreference(next === "system" ? { followSystem: true, mode: colorScheme() } : { followSystem: false, mode: next === "dark" ? "dark" : "light" })}
              />
            }
          />
          <Row
            name={t("settings.language")}
            action={
              /* Endonyms, not translated copy (web/ and the frozen spec). */
              <SegmentedControl
                size="md"
                label={t("settings.language")}
                value={effectiveLanguage()}
                options={[
                  { value: "en", title: "English" },
                  { value: "zh", title: "中文" },
                ]}
                onChange={(next) => void setLanguagePreference(next as Language)}
              />
            }
          />
          <Row
            name={t("settings.region")}
            action={
              <View class="w-56 max-w-full">
                <Select
                  size="md"
                  label={t("settings.region")}
                  value={region()}
                  options={[
                    { value: "china", title: t("settings.regionOptions.china") },
                    { value: "other", title: t("settings.regionOptions.other") },
                  ]}
                  onChange={(next) => void setRegionPreference(next === "china" ? "china" : "other")}
                />
              </View>
            }
          />
        </Group>
      </Section>
    </LedgerPage>
  );
}
