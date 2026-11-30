import { ExternalLink } from "lucide-react";
import { Button } from "@lumilio/ui";
import { LedgerPage, PageHeader, Section } from "@/components/page";
import { DefinitionList, Group, Row } from "@/components/ledger";
import { useI18n } from "@/lib/i18n.tsx";
import { getAppVersion } from "../../api/appVersion";

const REPOSITORY = "https://github.com/EdwinZhanCN/Lumilio-Photos";

function ExternalAction({ href, children }: { href: string; children: string }) {
  return (
    <Button
      variant="link"
      size="sm"
      trailingIcon={<ExternalLink />}
      render={<a href={href} target="_blank" rel="noreferrer" />}
    >
      {children}
    </Button>
  );
}

/** Settings, About: the version, the licences, and where the project lives. */
export default function AboutSection() {
  const { t, i18n } = useI18n();
  const termsFile = i18n.language.toLowerCase().startsWith("zh")
    ? "TERMS-OF-USE.zh-CN.txt"
    : "TERMS-OF-USE.en.txt";
  const version = getAppVersion();

  return (
    <LedgerPage header={<PageHeader title={t("settings.nav.about", "About")} />}>
      <Section
        label={t("settings.about.versionTitle", "Version")}
        description={t(
          "settings.about.versionDescription",
          "The build of Lumilio Photos this page belongs to.",
        )}
      >
        <DefinitionList
          labelWidth={120}
          items={[
            { label: t("settings.about.productLabel", "Product"), value: "Lumilio Photos" },
            {
              label: t("settings.about.versionLabel", "Version"),
              value: version ? (
                <span className="font-mono text-mono">{version}</span>
              ) : (
                <span className="text-fg-muted">
                  {t("settings.about.versionUnknown", "Not reported by this server.")}
                </span>
              ),
            },
          ]}
        />
      </Section>

      <Section
        label={t("settings.about.legalTitle", "Legal")}
        description={t(
          "settings.about.legalDescription",
          "Review the terms and licenses that apply to this installation.",
        )}
      >
        <Group>
          <Row
            name={t("settings.about.termsTitle", "Terms of Use")}
            description={t(
              "settings.about.termsDescription",
              "Responsibilities, beta software risks, automated analysis, warranty, and liability.",
            )}
            action={
              <ExternalAction href={`${REPOSITORY}/blob/main/desktop/licenses/${termsFile}`}>
                {t("settings.about.read", "Read")}
              </ExternalAction>
            }
          />
          <Row
            name={t("settings.about.licenseTitle", "Open-source license")}
            description={t(
              "settings.about.licenseDescription",
              "Lumilio Photos is licensed under GNU GPL version 3.",
            )}
            action={
              <ExternalAction href={`${REPOSITORY}/blob/main/LICENSE`}>
                {t("settings.about.viewLicense", "View license")}
              </ExternalAction>
            }
          />
          <Row
            name={t("settings.about.noticesTitle", "Third-party software notices")}
            description={t(
              "settings.about.noticesDescription",
              "Attribution and license texts for bundled Go, npm, and native dependencies.",
            )}
            action={
              <ExternalAction
                href={`${REPOSITORY}/blob/main/desktop/licenses/THIRD_PARTY_NOTICES.txt`}
              >
                {t("settings.about.viewNotices", "View notices")}
              </ExternalAction>
            }
          />
        </Group>
      </Section>

      <Section
        label={t("settings.about.projectTitle", "Project")}
        description={t(
          "settings.about.projectDescription",
          "Source code, release history, and issue reporting.",
        )}
      >
        <Group>
          <Row
            name="Lumilio Photos"
            mono={REPOSITORY}
            action={
              <ExternalAction href={REPOSITORY}>
                {t("settings.about.openRepository", "Open Repository")}
              </ExternalAction>
            }
          />
        </Group>
      </Section>
    </LedgerPage>
  );
}
