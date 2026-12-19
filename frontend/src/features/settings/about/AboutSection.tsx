// Settings, About: the version, the licences, and where the project lives
// (mirrors web/src/features/settings/flows/about/AboutSection.tsx).
import { Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Icon, Link } from "lumilio-ui";
import { LedgerPage, PageHeader, Section } from "../../../components/page";
import { DefinitionList, Group, Row } from "../../../components/ledger";
import { effectiveLanguage } from "../../../lib/preferences";
import { openExternal } from "../../../platform/download";

const REPOSITORY = "https://github.com/EdwinZhanCN/Lumilio-Photos";

/**
 * web/'s ExternalAction: a small link-variant button rendered as an `<a>`, so
 * a link (role and name), in `accent-text` with the external-link icon after
 * the words. web/ underlines it under the pointer; here it dims (Link's
 * `opacity` feedback), nsh having no hover text decoration.
 */
function ExternalAction(props: { label: string; url: string }) {
  return (
    <Link label={props.label} feedback="opacity" onPress={() => void openExternal(props.url)} class="h-7 flex-row items-center gap-1.5 rounded-md">
      <Text class="text-sm font-medium text-accent-text">{props.label}</Text>
      <View class="text-accent-text">
        <Icon name="lucide/external-link" size={16} />
      </View>
    </Link>
  );
}

export function AboutSection() {
  const terms = () =>
    effectiveLanguage().toLowerCase().startsWith("zh")
      ? "TERMS-OF-USE.zh-CN.txt"
      : "TERMS-OF-USE.en.txt";
  return (
    <LedgerPage header={<PageHeader title={t("settings.nav.about")} />}>
      <Section
        label={t("settings.about.versionTitle")}
        description={t("settings.about.versionDescription")}
      >
        <DefinitionList
          labelWidth={120}
          items={[
            { label: t("settings.about.productLabel"), value: "Lumilio Photos" },
            {
              label: t("settings.about.versionLabel"),
              value: <Text class="text-sm text-fg-muted">{t("settings.about.versionUnknown")}</Text>,
            },
          ]}
        />
      </Section>

      <Section label={t("settings.about.legalTitle")}>
        <Group>
          <Row
            name={t("settings.about.termsTitle")}
            description={t("settings.about.termsDescription")}
            action={
              <ExternalAction
                label={t("settings.about.read")}
                url={`${REPOSITORY}/blob/main/desktop/licenses/${terms()}`}
              />
            }
          />
          <Row
            name={t("settings.about.licenseTitle")}
            description={t("settings.about.licenseDescription")}
            action={
              <ExternalAction
                label={t("settings.about.viewLicense")}
                url={`${REPOSITORY}/blob/main/LICENSE`}
              />
            }
          />
          <Row
            name={t("settings.about.noticesTitle")}
            description={t("settings.about.noticesDescription")}
            action={
              <ExternalAction
                label={t("settings.about.viewNotices")}
                url={`${REPOSITORY}/blob/main/desktop/licenses/THIRD_PARTY_NOTICES.txt`}
              />
            }
          />
        </Group>
      </Section>

      <Section
        label={t("settings.about.projectTitle")}
        description={t("settings.about.projectDescription")}
      >
        <Group>
          <Row
            name="Lumilio Photos"
            mono={REPOSITORY}
            action={
              <ExternalAction label={t("settings.about.openRepository")} url={REPOSITORY} />
            }
          />
        </Group>
      </Section>
    </LedgerPage>
  );
}
