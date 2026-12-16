// web/'s About settings: the version (when the build reports one), the legal
// documents and the project, each opening in the browser.
import { Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, Heading } from "lumilio-ui";
import { effectiveLanguage } from "../../../lib/preferences";
import { openExternal } from "../../../platform/download";

const REPOSITORY = "https://github.com/EdwinZhanCN/Lumilio-Photos";

function Row(props: { name: string; description: string; action?: { label: string; url: string } }) {
  return (
    <View class="flex-row items-center gap-3 border-t border-border py-3">
      <View class="min-w-0 flex-1">
        <Text class="text-sm font-medium text-fg">{props.name}</Text>
        <Text class="text-xs text-fg-muted">{props.description}</Text>
      </View>
      {props.action ? <Button size="sm" variant="ghost" leadingIcon="lucide/external-link" label={props.action.label} onPress={() => void openExternal(props.action!.url)} /> : null}
    </View>
  );
}

export function AboutSection() {
  const terms = () => (effectiveLanguage().toLowerCase().startsWith("zh") ? "TERMS-OF-USE.zh-CN.txt" : "TERMS-OF-USE.en.txt");
  return (
    <View class="gap-6">
      <Heading level={1}>{t("settings.nav.about")}</Heading>
      <View class="gap-1">
        <Heading level={2}>{t("settings.about.versionTitle")}</Heading>
        <Text class="text-xs text-fg-muted">{t("settings.about.versionDescription")}</Text>
        <Row name={t("settings.about.productLabel")} description="Lumilio Photos" />
        <Row name={t("settings.about.versionLabel")} description={t("settings.about.versionUnknown")} />
      </View>
      <View class="gap-1">
        <Heading level={2}>{t("settings.about.legalTitle")}</Heading>
        <Row name={t("settings.about.termsTitle")} description={t("settings.about.termsDescription")} action={{ label: t("settings.about.read"), url: `${REPOSITORY}/blob/main/desktop/licenses/${terms()}` }} />
        <Row name={t("settings.about.licenseTitle")} description={t("settings.about.licenseDescription")} action={{ label: t("settings.about.viewLicense"), url: `${REPOSITORY}/blob/main/LICENSE` }} />
        <Row name={t("settings.about.noticesTitle")} description={t("settings.about.noticesDescription")} action={{ label: t("settings.about.viewNotices"), url: `${REPOSITORY}/blob/main/desktop/licenses/THIRD_PARTY_NOTICES.txt` }} />
      </View>
      <View class="gap-1">
        <Heading level={2}>{t("settings.about.projectTitle")}</Heading>
        <Row name="Lumilio Photos" description={t("settings.about.projectDescription")} action={{ label: t("settings.about.openRepository"), url: REPOSITORY }} />
      </View>
    </View>
  );
}
