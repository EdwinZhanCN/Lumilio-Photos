import type { ReactNode } from "react";
import { LedgerPage, PageHeader, Section } from "@/components/page";
import { Group, Row, type GroupColumn } from "@/components/ledger";
import { useBreadcrumbs } from "@/components/breadcrumbs";
import { useBrowseScope } from "@/features/repositories";
import { useRecentEdits } from "@/features/studio";
import type { IconName } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";
import { useUtilityCounts, type UtilityCount } from "../../api/useUtilityCounts";
import { UTILITY_CLASSIFIERS, getUtilityClassifierTitle } from "../../model/utilityClassifiers";
import { ScopeSelect } from "../../components/ScopeSelect";

interface UtilityView {
  key: string;
  to: string;
  /** The tier-one noun that stands for this view. */
  icon: IconName;
  name: string;
  description: string;
  /** The count cell: already phrased with its unit, or null for a dash. */
  count: ReactNode;
}

function cell(count: UtilityCount, format: (value: number) => string): ReactNode {
  if (count === null) return null;
  return <span className={count === 0 ? "text-fg-faint" : undefined}>{format(count)}</span>;
}

/** Utilities: one Ledger group of derived views, each with its count where the API has one. */
export default function Utilities() {
  const { t } = useI18n();
  const { scopedRepositoryId } = useBrowseScope();
  const counts = useUtilityCounts(scopedRepositoryId);
  const { edits } = useRecentEdits();

  useBreadcrumbs([{ label: t("collections.sections.utilities", "Utilities") }]);

  const sets = (value: number) =>
    t("collections.utilities.units.sets", { count: value, defaultValue: "{{count}} sets" });
  const assets = (value: number) =>
    t("collections.utilities.units.assets", { count: value, defaultValue: "{{count}} assets" });
  const links = (value: number) =>
    t("collections.utilities.units.links", { count: value, defaultValue: "{{count}} links" });

  const classifierDescriptions = {
    documents: t(
      "collections.utilities.classifiers.documents.sentence",
      "Assets that image analysis found to be documents.",
    ),
    receipts: t(
      "collections.utilities.classifiers.receipts.sentence",
      "Assets that image analysis found to be receipts.",
    ),
    illustration: t(
      "collections.utilities.classifiers.illustration.sentence",
      "Assets that image analysis found to be drawings or illustrations.",
    ),
  } as const;

  const views: UtilityView[] = [
    {
      key: "duplicates",
      to: "/collections/utilities/duplicates",
      icon: "duplicates",
      name: t("collections.utilities.duplicates.title", "Duplicates"),
      description: t(
        "collections.utilities.duplicates.sentence",
        "Sets of assets that look like the same picture.",
      ),
      count: cell(counts.duplicates, sets),
    },
    ...UTILITY_CLASSIFIERS.map((classifier): UtilityView => ({
      key: classifier.slug,
      to: `/collections/utilities/${classifier.slug}`,
      icon: classifier.icon,
      name: getUtilityClassifierTitle(t, classifier.slug),
      description: classifierDescriptions[classifier.slug],
      count: cell(counts.classifiers[classifier.slug], assets),
    })),
    {
      // The Server keeps no list of edits today: the count is this browser's own list.
      key: "edited",
      to: "/collections/utilities/edited",
      icon: "edited",
      name: t("collections.utilities.edited.title", "Edited"),
      description: t(
        "collections.utilities.edited.sentence",
        "Assets you edited in Studio in this browser.",
      ),
      count: cell(edits.length, assets),
    },
    {
      key: "shared-links",
      to: "/collections/shared-links",
      icon: "shared-links",
      name: t("collections.utilities.sharedLinks.title", "Shared links"),
      description: t(
        "collections.utilities.sharedLinks.sentence",
        "Links that let other people see your assets.",
      ),
      count: cell(counts.sharedLinks, links),
    },
    {
      key: "insights",
      to: "/collections/utilities/insights",
      icon: "insights",
      name: t("collections.utilities.insights.title", "Insights"),
      description: t(
        "collections.utilities.insights.sentence",
        "How, when, and with what you shoot.",
      ),
      count: null,
    },
  ];

  const columns = [
    { label: t("collections.utilities.countColumn", "Count"), align: "right", width: 112 },
  ] satisfies GroupColumn[];

  return (
    <LedgerPage
      header={
        <PageHeader
          title={t("collections.sections.utilities", "Utilities")}
          actions={<ScopeSelect />}
        />
      }
    >
      <Section
        label={t("collections.utilities.section", "Views")}
        description={t(
          "collections.utilities.sectionSentence",
          "Ways of looking at your assets that Lumilio works out for you.",
        )}
      >
        <Group aria-label={t("collections.sections.utilities", "Utilities")} columns={columns}>
          {views.map((view) => (
            <Row
              key={view.key}
              to={view.to}
              icon={view.icon}
              name={view.name}
              description={view.description}
              cells={[view.count]}
            />
          ))}
        </Group>
      </Section>
    </LedgerPage>
  );
}
