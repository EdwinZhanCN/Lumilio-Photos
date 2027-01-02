// web/'s Tags (TagsFlow): a LedgerPage whose one Section lists every tag
// through CollectionState, with its source and count, searched and filtered by
// source; a tag opens its assets. The table sorts by count, most first, and
// its Tag and Assets headers sort (web/'s TableHeaderCell: a second press
// turns the direction; ties by name). nsh has no aria-sort, so the direction
// is the header's arrow only.
import { computed, effect, signal, Text, untracked, View, windowSize } from "nsh";
import { t } from "nsh/i18n";
import { Badge, SearchField, Skeleton, TextLink } from "lumilio-ui";
import { LedgerPage, PageHeader, Section } from "../../../components/page";
import { CollectionState, EmptyState, type CollectionStatus } from "../../../components/collection";
import { SegmentedControl, Table, TableBody, TableCell, TableHead, TableHeaderCell, TableRow } from "lumilio-ui/controls";
import { useBreadcrumbs } from "../../../lib/breadcrumbs";
import { localizeAPIProblem } from "../../../lib/problem";
import { api } from "../../../lib/session";
import { onLibraryChange } from "../../../lib/libraryVersion";
import { browseRepositoryId } from "../../../lib/preferences";
import { ScopeSelect } from "../../repositories";
import { encodeTagKey } from "../model/keys";

type Tag = { tag_id: number; tag_name: string; source?: string; asset_count: number };
/** The most tags one request asks for; a longer vocabulary is narrowed by search (web/'s TAG_LIMIT). */
const TAG_LIMIT = 500;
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

export function TagsPage(props: { navigate: (path: string) => void }) {
  useBreadcrumbs(() => [{ label: t("collections.sections.tags") }]);
  const tags = signal<Tag[] | null>(null);
  const failure = signal("");
  const search = signal("");
  const source = signal<"all" | "user" | "zeroshot">("all");
  // Only the latest request counts: a faster answer to an older search
  // never replaces a newer one.
  let generation = 0;
  // What the tags shown answer: a failure to read those again leaves them.
  let shownFor: string | null = null;
  const load = () => {
    const mine = ++generation;
    const asked = JSON.stringify([browseRepositoryId(), source(), search().trim()]);
    const fail = (error: unknown) => {
      if (mine === generation && asked !== shownFor) failure.set(localizeAPIProblem(error, t("collections.tags.loadError")));
    };
    void api
      .GET("/api/v1/assets/tag-summaries", {
        params: { query: { limit: TAG_LIMIT, repository_id: browseRepositoryId() ?? undefined, source: source() === "all" ? undefined : source(), q: search().trim() || undefined } },
      } as never)
      .then(({ data, error }) => {
        if (mine !== generation) return;
        if (!data) return fail(error);
        shownFor = asked;
        tags.set((data as { tags?: Tag[] }).tags ?? []);
        failure.set("");
      }, fail);
  };
  // web/'s useTagSummaries keys on the scope, the source and the deferred
  // search: any of them loads again, a typed search after a short pause.
  let typed: string | null = null;
  effect(() => {
    browseRepositoryId();
    source();
    const query = search();
    const pause = typed !== null && query !== typed ? 250 : 0;
    typed = query;
    if (pause === 0) return untracked(load);
    const timer = setTimeout(load, pause);
    return () => clearTimeout(timer);
  });
  onLibraryChange(load);
  const sort = signal<Sort>({ key: "count", direction: "desc" });
  const sorted = computed(() => (tags() ? sortTags(tags()!, sort()) : null));
  const toggle = (key: Sort["key"]) => sort.set(sort().key === key ? { key, direction: sort().direction === "asc" ? "desc" : "asc" } : { key, direction: key === "name" ? "asc" : "desc" });
  const directionOf = (key: Sort["key"]) => (sort().key === key ? sort().direction : null);
  // web/'s Source column steps aside below its `sm` container width (384 px).
  const phone = computed(() => windowSize().width < 480);
  const filtering = computed(() => search().trim() !== "" || source() !== "all");
  const status = computed<CollectionStatus>(() => (failure() ? "error" : tags() === null ? "loading" : tags()!.length > 0 ? "ready" : filtering() ? "filtered-empty" : "empty"));
  return (
    <LedgerPage header={<PageHeader title={t("collections.sections.tags")} count={status() === "ready" && !filtering() ? tags()!.length : undefined} actions={<ScopeSelect />} />}>
      <Section label={t("collections.tags.section")} description={t("collections.tags.sectionSentence")}>
        <View class="gap-3">
          <View class="flex-row flex-wrap items-center gap-3">
            <View class="w-56 max-w-full">
              <SearchField
                size="sm"
                label={t("collections.tags.searchLabel")}
                placeholder={t("collections.tags.searchPlaceholder")}
                value={search()}
                onChange={(value) => search.set(value)}
                onSubmit={() => load()}
              />
            </View>
            <SegmentedControl
              size="sm"
              label={t("collections.tags.sourceLabel")}
              value={source()}
              onChange={(value) => source.set(value as "all" | "user" | "zeroshot")}
              options={[
                { value: "all", title: t("collections.tags.sourceAll") },
                { value: "user", title: t("collections.tags.sourceManual") },
                { value: "zeroshot", title: t("collections.tags.sourceAI") },
              ]}
            />
          </View>
          <CollectionState
            status={status()}
            loading={
              <View class="gap-2">
                <Skeleton height={32} />
                <Skeleton height={44} />
                <Skeleton height={44} />
              </View>
            }
            empty={<EmptyState icon="tags" part="collections" title={t("collections.tags.emptyTitle")} sentence={t("collections.tags.empty")} />}
            filteredEmpty={{
              onClear: () => {
                search.set("");
                source.set("all");
              },
              title: t("collections.tags.filteredEmptyTitle"),
              sentence: t("collections.tags.filteredEmptySentence"),
            }}
            error={{ message: failure(), onRetry: load }}
          >
            <Table label={t("collections.sections.tags")}>
              <TableHead>
                <TableRow header>
                  <TableHeaderCell sort={directionOf("name")} onSort={() => toggle("name")}>
                    {t("collections.tags.nameColumn")}
                  </TableHeaderCell>
                  <If when={!phone()}>
                    <TableHeaderCell width={120}>{t("collections.tags.sourceColumn")}</TableHeaderCell>
                  </If>
                  <TableHeaderCell align="right" width={96} sort={directionOf("count")} onSort={() => toggle("count")}>
                    {t("collections.tags.countColumn")}
                  </TableHeaderCell>
                </TableRow>
              </TableHead>
              <TableBody>
                <Each of={sorted() ?? []} key={(tag) => `${tag.tag_id}:${tag.source ?? ""}`}>
                  {(tag) => (
                    <TableRow>
                      <TableCell>
                        <TextLink
                          label={tag().tag_name}
                          tone="fg"
                          strong
                          class="self-start"
                          onPress={() => props.navigate(`/collections/tags/${encodeTagKey({ tagName: tag().tag_name, source: tag().source ?? "" })}`)}
                        />
                      </TableCell>
                      <If when={!phone()}>
                        <TableCell width={120}>
                          <Badge>{tag().source === "zeroshot" ? t("collections.tags.sourceAI") : t("collections.tags.sourceManual")}</Badge>
                        </TableCell>
                      </If>
                      <TableCell width={96} numeric muted zero={(tag().asset_count ?? 0) === 0}>
                        {(tag().asset_count ?? 0).toLocaleString()}
                      </TableCell>
                    </TableRow>
                  )}
                </Each>
              </TableBody>
            </Table>
            <If when={(tags()?.length ?? 0) >= TAG_LIMIT}>
              <Text class="text-xs text-fg-muted">{t("collections.tags.limited", { limit: TAG_LIMIT })}</Text>
            </If>
          </CollectionState>
        </View>
      </Section>
    </LedgerPage>
  );
}
