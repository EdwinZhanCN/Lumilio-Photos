// web/'s Utilities: one table of derived views, each with its count where the
// API has one (a dash otherwise). Edited counts this device's own list of
// Studio edits (studio/recentEdits).
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Heading, Icon } from "lumilio-ui";
import { tn } from "../../../lib/i18n";
import { api } from "../../../lib/session";
import { readRecentEdits } from "../../studio";
import { UTILITY_CLASSIFIERS, type UtilityClassifierSlug } from "./classifiers";

type Count = number | null;

export function UtilitiesPage(props: { navigate: (path: string) => void }) {
  const duplicates = signal<Count>(null);
  const links = signal<Count>(null);
  const edited = signal<Count>(null);
  void readRecentEdits().then((list) => edited.set(list.length));
  const classifiers = signal<Partial<Record<UtilityClassifierSlug, Count>>>({});
  void api.GET("/api/v1/duplicates/summary", { params: { query: {} } } as never).then(({ data }) => duplicates.set(data ? ((data as { pending_groups?: number }).pending_groups ?? 0) : null), () => null);
  void api.GET("/api/v1/share-links", {}).then(({ data }) => links.set(data ? (data.items ?? []).filter((link) => link.status === "active").length : null), () => null);
  for (const classifier of UTILITY_CLASSIFIERS) {
    void api
      .GET("/api/v1/assets/tag-summaries", { params: { query: { source: "zeroshot", q: classifier.tagName, limit: 20 } } } as never)
      .then(({ data }) => {
        const tags = (data as { tags?: { tag_name: string; asset_count?: number }[] } | undefined)?.tags;
        if (tags) classifiers.set({ ...classifiers(), [classifier.slug]: tags.find((tag) => tag.tag_name === classifier.tagName)?.asset_count ?? 0 });
      }, () => null);
  }
  const unit = (key: string, count: Count) => (count === null ? "—" : tn(key, count));
  const views = () => [
    { key: "duplicates", to: "/collections/utilities/duplicates", name: t("collections.utilities.duplicates.title"), sentence: t("collections.utilities.duplicates.sentence"), count: unit("collections.utilities.units.sets", duplicates()) },
    ...UTILITY_CLASSIFIERS.map((classifier) => ({
      key: classifier.slug,
      to: `/collections/utilities/${classifier.slug}`,
      name: t(`collections.utilities.classifiers.${classifier.slug}.title`),
      sentence: t(`collections.utilities.classifiers.${classifier.slug}.sentence`),
      count: unit("collections.utilities.units.assets", classifiers()[classifier.slug] ?? null),
    })),
    { key: "edited", to: "/collections/utilities/edited", name: t("collections.utilities.edited.title"), sentence: t("collections.utilities.edited.sentence"), count: unit("collections.utilities.units.assets", edited()) },
    { key: "shared-links", to: "/collections/shared-links", name: t("collections.utilities.sharedLinks.title"), sentence: t("collections.utilities.sharedLinks.sentence"), count: unit("collections.utilities.units.links", links()) },
    { key: "insights", to: "/collections/utilities/insights", name: t("collections.utilities.insights.title"), sentence: t("collections.utilities.insights.sentence"), count: "—" },
  ];
  return (
    <View class="flex-1 gap-4">
      <Heading level={1}>{t("collections.sections.utilities")}</Heading>
      <View role="table" accessibilityLabel={t("collections.sections.utilities")} class="overflow-hidden rounded-lg border border-border">
        <View role="row" class="flex-row items-center gap-4 bg-bg-sunken px-3.5 py-2">
          <View role="columnheader" class="min-w-0 flex-1"><Text class="text-xs text-fg-subtle">{t("collections.utilities.section")}</Text></View>
          <View role="columnheader" class="w-28 items-end"><Text class="text-xs text-fg-subtle">{t("collections.utilities.countColumn")}</Text></View>
        </View>
        {views().map((view) => (
          <View role="row" class="flex-row items-center gap-4 border-t border-border px-3.5 py-2.5">
            <View role="cell" class="min-w-0 flex-1">
              <View role="link" accessibilityLabel={view.name} onPress={() => props.navigate(view.to)} class="flex-row items-center gap-2">
                <Text class="text-sm font-medium text-fg">{view.name}</Text>
                <Icon name="lucide/chevron-right" size={14} />
              </View>
              <Text class="text-xs text-fg-muted">{view.sentence}</Text>
            </View>
            <View role="cell" class="w-28 items-end">
              <Text class="text-sm text-fg">{view.count}</Text>
            </View>
          </View>
        ))}
      </View>
    </View>
  );
}
