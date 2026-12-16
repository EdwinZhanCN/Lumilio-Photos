// web/'s Tags: every tag with its source and count, searched and filtered by
// source; a tag opens its assets. The table sorts by count, most first, and
// its Tag and Assets headers sort (web/'s TableHeaderCell: a second press
// turns the direction; ties by name). nsh has no aria-sort, so the direction
// is the header's arrow only.
import { computed, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Empty, Heading, Icon, SearchField, Spinner } from "lumilio-ui";
import { SegmentedControl } from "lumilio-ui/controls";
import { localizeAPIProblem } from "../../../lib/problem";
import { api } from "../../../lib/session";
import { encodeTagKey } from "../model/keys";

type Tag = { tag_id: number; tag_name: string; source?: string; asset_count: number };
type Sort = { key: "name" | "count"; direction: "asc" | "desc" };

/**
 * web/'s TagsFlow order: by name, or by count with ties by name. Names compare
 * with localeCompare, not web/'s Intl.Collator, which QuickJS lacks
 * (contract 5).
 */
export function sortTags(tags: Tag[], sort: Sort): Tag[] {
  const byName = (a: Tag, b: Tag) => (a.tag_name ?? "").localeCompare(b.tag_name ?? "");
  const sign = sort.direction === "asc" ? 1 : -1;
  return [...tags].sort((a, b) => (sort.key === "name" ? sign * byName(a, b) : sign * ((a.asset_count ?? 0) - (b.asset_count ?? 0)) || byName(a, b)));
}

function SortHeader(props: { label: string; direction: "asc" | "desc" | null; end?: boolean; onPress: () => void }) {
  return (
    <View role="button" accessibilityLabel={props.label} onPress={props.onPress} class={`flex-row items-center gap-1 ${props.end ? "justify-end" : ""}`}>
      <Text class={`text-xs ${props.direction ? "text-fg" : "text-fg-subtle"}`}>{props.label}</Text>
      {props.direction ? <Icon name={props.direction === "asc" ? "lucide/arrow-up" : "lucide/arrow-down"} size={12} /> : null}
    </View>
  );
}

export function TagsPage(props: { navigate: (path: string) => void }) {
  const tags = signal<Tag[] | null>(null);
  const failure = signal("");
  const search = signal("");
  const source = signal<"all" | "user" | "zeroshot">("all");
  const load = () =>
    void api
      .GET("/api/v1/assets/tag-summaries", { params: { query: { limit: 500, source: source() === "all" ? undefined : source(), q: search().trim() || undefined } } } as never)
      .then(
        ({ data, error }) => {
          if (!data) return failure.set(localizeAPIProblem(error, t("collections.tags.loadError")));
          tags.set((data as { tags?: Tag[] }).tags ?? []);
          failure.set("");
        },
        (error) => failure.set(localizeAPIProblem(error, t("collections.tags.loadError"))),
      );
  load();
  const sort = signal<Sort>({ key: "count", direction: "desc" });
  const sorted = computed(() => (tags() ? sortTags(tags()!, sort()) : null));
  const toggle = (key: Sort["key"]) =>
    sort.set(sort().key === key ? { key, direction: sort().direction === "asc" ? "desc" : "asc" } : { key, direction: key === "name" ? "asc" : "desc" });
  const directionOf = (key: Sort["key"]) => (sort().key === key ? sort().direction : null);
  const filtering = computed(() => search().trim() !== "" || source() !== "all");
  return (
    <View class="flex-1 gap-4">
      <Heading level={1}>{t("collections.sections.tags")}</Heading>
      <View class="flex-row items-center gap-2">
        <View class="w-72">
          <SearchField label={t("collections.tags.searchLabel")} value={search()} onChange={(value) => search.set(value)} onSubmit={load} />
        </View>
        <SegmentedControl
          label={t("collections.tags.sourceLabel")}
          value={source()}
          onChange={(value) => {
            source.set(value as "all" | "user" | "zeroshot");
            load();
          }}
          options={[
            { value: "all", title: t("collections.tags.sourceAll") },
            { value: "user", title: t("collections.tags.sourceManual") },
            { value: "zeroshot", title: t("collections.tags.sourceAI") },
          ]}
        />
      </View>
      {failure() ? (
        <Alert tone="danger" action={<Button size="sm" label={t("common.retry")} onPress={load} />}>{failure()}</Alert>
      ) : tags() === null ? (
        <Spinner label={t("common.loading")} />
      ) : tags()!.length === 0 ? (
        filtering() ? (
          <Empty title={t("collections.tags.filteredEmptyTitle")} description={t("collections.tags.filteredEmptySentence")} />
        ) : (
          <Empty icon="tags" title={t("collections.tags.emptyTitle")} />
        )
      ) : (
        <View role="table" accessibilityLabel={t("collections.sections.tags")} class="overflow-hidden rounded-lg border border-border">
          <View role="row" class="flex-row items-center gap-4 bg-bg-sunken px-3.5 py-2">
            <View role="columnheader" class="min-w-0 flex-1"><SortHeader label={t("collections.tags.nameColumn")} direction={directionOf("name")} onPress={() => toggle("name")} /></View>
            <View role="columnheader" class="w-24"><Text class="text-xs text-fg-subtle">{t("collections.tags.sourceColumn")}</Text></View>
            <View role="columnheader" class="w-20 items-end"><SortHeader label={t("collections.tags.countColumn")} direction={directionOf("count")} end onPress={() => toggle("count")} /></View>
          </View>
          {sorted()!.map((tag) => (
            <View role="row" class="flex-row items-center gap-4 border-t border-border px-3.5 py-2">
              <View role="cell" class="min-w-0 flex-1">
                <View role="link" accessibilityLabel={tag.tag_name} onPress={() => props.navigate(`/collections/tags/${encodeTagKey({ tagName: tag.tag_name, source: tag.source ?? "" })}`)}>
                  <Text class="text-sm font-medium text-fg">{tag.tag_name}</Text>
                </View>
              </View>
              <View role="cell" class="w-24">
                <Text class="text-sm text-fg-muted">{tag.source === "zeroshot" ? t("collections.tags.sourceAI") : t("collections.tags.sourceManual")}</Text>
              </View>
              <View role="cell" class="w-20 items-end">
                <Text class={`text-sm ${tag.asset_count ? "text-fg" : "text-fg-subtle"}`}>{String(tag.asset_count ?? 0)}</Text>
              </View>
            </View>
          ))}
        </View>
      )}
    </View>
  );
}
