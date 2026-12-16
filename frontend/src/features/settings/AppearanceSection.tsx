// Settings, Appearance: theme, language and region for this device
// (web/src/features/settings/flows/appearance/AppearanceSection.tsx on nsh).
import { colorScheme, Text, View } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { t } from "nsh/i18n";
import { Heading, Surface } from "lumilio-ui";
import { SegmentedControl, Select } from "lumilio-ui/controls";
import {
  effectiveLanguage,
  region,
  setLanguagePreference,
  setRegionPreference,
  setThemePreference,
  theme,
  type Language,
} from "../../lib/preferences";

function Row(props: { name: string; children: JSX.Element }) {
  return (
    <View class="flex-row items-center justify-between gap-4 py-2">
      <Text accessibilityElementsHidden class="text-sm text-fg">{props.name}</Text>
      {props.children}
    </View>
  );
}

export function AppearanceSection() {
  // Read where shown: a component body runs once.
  const themeChoice = () => (theme().followSystem ? "system" : theme().mode);
  return (
    <View class="max-w-2xl gap-4">
      <Heading level={1}>{t("settings.nav.appearance")}</Heading>
      <Surface>
        <View class="gap-1">
          <Text class="text-sm font-semibold text-fg">{t("settings.appearanceSettings.sectionTitle")}</Text>
          <Text class="text-xs text-fg-muted">{t("settings.appearanceSettings.description")}</Text>
          <Row name={t("settings.appearanceSettings.theme.label")}>
            <SegmentedControl
              label={t("settings.appearanceSettings.theme.label")}
              value={themeChoice()}
              options={[
                { value: "light", title: t("settings.appearanceSettings.theme.light") },
                { value: "dark", title: t("settings.appearanceSettings.theme.dark") },
                { value: "system", title: t("settings.appearanceSettings.theme.system") },
              ]}
              onChange={(next) =>
                void setThemePreference(next === "system" ? { followSystem: true, mode: colorScheme() } : { followSystem: false, mode: next === "dark" ? "dark" : "light" })
              }
            />
          </Row>
          <Row name={t("settings.language")}>
            {/* Endonyms, not translated copy (web/ and the frozen spec). */}
            <SegmentedControl
              label={t("settings.language")}
              value={effectiveLanguage()}
              options={[{ value: "en", title: "English" }, { value: "zh", title: "中文" }]}
              onChange={(next) => void setLanguagePreference(next as Language)}
            />
          </Row>
          <Row name={t("settings.region")}>
            <Select
              label={t("settings.region")}
              value={region()}
              options={[
                { value: "china", title: t("settings.regionOptions.china") },
                { value: "other", title: t("settings.regionOptions.other") },
              ]}
              onChange={(next) => void setRegionPreference(next === "china" ? "china" : "other")}
            />
          </Row>
        </View>
      </Surface>
    </View>
  );
}
