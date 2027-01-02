// web/'s Utilities (UtilitiesFlow): a LedgerPage with one Group of derived
// views, each a pressable Row with its tier-one icon and its count where the
// API has one (a dash otherwise, a faint zero); no tiles. The counts follow
// the browse scope (web/'s useUtilityCounts(repositoryId)); Edited counts
// the Server's list of Studio edits.
import { effect, signal, Text, untracked } from "nsh";
import { t } from "nsh/i18n";
import type { IconName } from "lumilio-ui";
import { LedgerPage, PageHeader, Section } from "../../../components/page";
import { Group, Row } from "../../../components/ledger";
import { useBreadcrumbs } from "../../../lib/breadcrumbs";
import { tn } from "../../../lib/i18n";
import { onLibraryChange } from "../../../lib/libraryVersion";
import { browseRepositoryId } from "../../../lib/preferences";
import { api } from "../../../lib/session";
import { ScopeSelect } from "../../repositories";
import { loadEdited } from "./edited";
import { UTILITY_CLASSIFIERS, type UtilityClassifierSlug } from "./classifiers";

/** `null`: the Server has not told us (loading or unavailable), drawn as a dash. */
type Count = number | null;

export function UtilitiesPage(props: { navigate: (path: string) => void }) {
  useBreadcrumbs(() => [{ label: t("collections.sections.utilities") }]);
  const duplicates = signal<Count>(null);
  const links = signal<Count>(null);
  const edited = signal<Count>(null);
  const classifiers = signal<Partial<Record<UtilityClassifierSlug, Count>>>({});
  void api.GET("/api/v1/share-links", {}).then(
    ({ data }) => links.set(data ? (data.items ?? []).filter((link) => link.status === "active").length : null),
    () => null,
  );
  // Only the latest scope's answers count.
  let generation = 0;
  const loadScoped = (repositoryId: string | undefined) => {
    const mine = ++generation;
    void api.GET("/api/v1/duplicates/summary", { params: { query: repositoryId ? { repository_id: repositoryId } : {} } } as never).then(
      ({ data }) => {
        if (mine === generation) duplicates.set(data ? ((data as { pending_groups?: number }).pending_groups ?? 0) : null);
      },
      () => null,
    );
    void loadEdited(repositoryId, 0, 1).then(
      (page) => {
        if (mine === generation) edited.set(page.total);
      },
      () => null,
    );
    for (const classifier of UTILITY_CLASSIFIERS) {
      void api.GET("/api/v1/assets/tag-summaries", { params: { query: { repository_id: repositoryId, source: "zeroshot", q: classifier.tagName, limit: 20 } } } as never).then(
        ({ data }) => {
          if (mine !== generation) return;
          const tags = (data as { tags?: { tag_name: string; asset_count?: number }[] } | undefined)?.tags;
          classifiers.update((counts) => ({ ...counts, [classifier.slug]: tags ? (tags.find((tag) => tag.tag_name === classifier.tagName)?.asset_count ?? 0) : null }));
        },
        () => null,
      );
    }
  };
  effect(() => {
    const scope = browseRepositoryId() ?? undefined;
    untracked(() => loadScoped(scope));
  });
  onLibraryChange(() => loadScoped(browseRepositoryId() ?? undefined));
  // web/'s count cell: phrased with its unit, a zero in `fg-faint`, a dash while unknown.
  const cell = (key: string, count: Count) => (count === null ? null : <Text class={`tabular-nums text-sm ${count === 0 ? "text-fg-faint" : "text-fg-muted"}`}>{tn(key, count)}</Text>);
  const views = (): { key: string; to: string; icon: IconName; name: string; description: string; count: Count; unit: string }[] => [
    {
      key: "duplicates",
      to: "/collections/utilities/duplicates",
      icon: "duplicates",
      name: t("collections.utilities.duplicates.title"),
      description: t("collections.utilities.duplicates.sentence"),
      count: duplicates(),
      unit: "collections.utilities.units.sets",
    },
    ...UTILITY_CLASSIFIERS.map((classifier) => ({
      key: classifier.slug,
      to: `/collections/utilities/${classifier.slug}`,
      icon: classifier.icon as IconName,
      name: t(`collections.utilities.classifiers.${classifier.slug}.title`),
      description: t(`collections.utilities.classifiers.${classifier.slug}.sentence`),
      count: classifiers()[classifier.slug] ?? null,
      unit: "collections.utilities.units.assets",
    })),
    {
      key: "edited",
      to: "/collections/utilities/edited",
      icon: "edited",
      name: t("collections.utilities.edited.title"),
      description: t("collections.utilities.edited.sentence"),
      count: edited(),
      unit: "collections.utilities.units.assets",
    },
    {
      key: "shared-links",
      to: "/collections/shared-links",
      icon: "shared-links",
      name: t("collections.utilities.sharedLinks.title"),
      description: t("collections.utilities.sharedLinks.sentence"),
      count: links(),
      unit: "collections.utilities.units.links",
    },
    {
      key: "insights",
      to: "/collections/utilities/insights",
      icon: "insights",
      name: t("collections.utilities.insights.title"),
      description: t("collections.utilities.insights.sentence"),
      count: null,
      unit: "",
    },
  ];
  return (
    <LedgerPage header={<PageHeader title={t("collections.sections.utilities")} actions={<ScopeSelect />} />}>
      <Section label={t("collections.utilities.section")} description={t("collections.utilities.sectionSentence")}>
        <Group label={t("collections.sections.utilities")} columns={[{ label: t("collections.utilities.countColumn"), align: "right", width: 112 }]}>
          <Each of={views()} key={(view) => view.key}>
            {(view) => <Row icon={view().icon} name={view().name} description={view().description} cells={[cell(view().unit, view().count)]} onPress={() => props.navigate(view().to)} />}
          </Each>
        </Group>
      </Section>
    </LedgerPage>
  );
}
