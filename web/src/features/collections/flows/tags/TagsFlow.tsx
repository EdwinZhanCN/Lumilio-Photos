import { useDeferredValue, useMemo, useState } from "react";
import { Link } from "react-router-dom";
import { Search } from "lucide-react";
import {
  Badge,
  Input,
  SegmentedControl,
  Skeleton,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeaderCell,
  TableRow,
} from "@lumilio/ui";
import { LedgerPage, PageHeader, Section } from "@/components/page";
import { CollectionState, EmptyState } from "@/components/collection";
import { useBreadcrumbs } from "@/components/breadcrumbs";
import { useBrowseScope } from "@/features/repositories";
import { useI18n } from "@/lib/i18n.tsx";
import { localizeProblem } from "@/lib/http-commons/problem";
import { useTagSummaries } from "../../api/useTagSummaries";
import { ScopeSelect } from "../../components/ScopeSelect";
import { encodeTagKey } from "../../model/tagKey";

type SourceFilter = "all" | "user" | "zeroshot";
type SortKey = "name" | "count";
type SortDirection = "asc" | "desc";

/** The most tags one request asks for; a longer vocabulary is narrowed by search. */
const TAG_LIMIT = 500;

/** Tags index: a Ledger table of every tag and how many assets carry it. A tag opens as a Table. */
export default function Tags() {
  const { t, i18n } = useI18n();
  const { scopedRepositoryId } = useBrowseScope();
  const [search, setSearch] = useState("");
  const [sourceFilter, setSourceFilter] = useState<SourceFilter>("all");
  const [sort, setSort] = useState<{ key: SortKey; direction: SortDirection }>({
    key: "count",
    direction: "desc",
  });
  const deferredSearch = useDeferredValue(search.trim());

  const query = useTagSummaries({
    repositoryId: scopedRepositoryId,
    source: sourceFilter === "all" ? undefined : sourceFilter,
    query: deferredSearch || undefined,
    limit: TAG_LIMIT,
  });

  useBreadcrumbs([{ label: t("collections.sections.tags", "Tags") }]);

  const tags = useMemo(() => {
    const collator = new Intl.Collator(i18n.resolvedLanguage || i18n.language);
    const sign = sort.direction === "asc" ? 1 : -1;
    return [...(query.data?.tags ?? [])].sort((a, b) =>
      sort.key === "name"
        ? sign * collator.compare(a.tag_name ?? "", b.tag_name ?? "")
        : sign * ((a.asset_count ?? 0) - (b.asset_count ?? 0)) ||
          collator.compare(a.tag_name ?? "", b.tag_name ?? ""),
    );
  }, [query.data, sort, i18n.language, i18n.resolvedLanguage]);

  const isFiltered = deferredSearch !== "" || sourceFilter !== "all";
  const status = query.isPending
    ? "loading"
    : query.isError
      ? "error"
      : tags.length === 0
        ? isFiltered
          ? "filtered-empty"
          : "empty"
        : "ready";

  const toggleSort = (key: SortKey) =>
    setSort((current) =>
      current.key === key
        ? { key, direction: current.direction === "asc" ? "desc" : "asc" }
        : { key, direction: key === "name" ? "asc" : "desc" },
    );
  const sortOf = (key: SortKey) => (sort.key === key ? sort.direction : null);

  return (
    <LedgerPage
      header={
        <PageHeader
          title={t("collections.sections.tags", "Tags")}
          count={status === "ready" && !isFiltered ? tags.length : undefined}
          actions={<ScopeSelect />}
        />
      }
    >
      <Section
        label={t("collections.tags.section", "All tags")}
        description={t(
          "collections.tags.sectionSentence",
          "Words that describe your assets, added by you or by image analysis. Choose one to see its assets.",
        )}
      >
        <div className="flex flex-wrap items-center gap-3">
          <div className="w-56 max-w-full">
            <Input
              size="sm"
              leadingIcon={<Search />}
              aria-label={t("collections.tags.searchLabel", "Search tags")}
              placeholder={t("collections.tags.searchPlaceholder", "Search tags")}
              value={search}
              onChange={(event) => setSearch(event.target.value)}
            />
          </div>
          <SegmentedControl
            size="sm"
            aria-label={t("collections.tags.sourceLabel", "Tag source")}
            value={sourceFilter}
            onValueChange={(next) => setSourceFilter(next as SourceFilter)}
            options={[
              { value: "all", label: t("collections.tags.sourceAll", "All") },
              { value: "user", label: t("collections.tags.sourceManual", "Manual") },
              { value: "zeroshot", label: t("collections.tags.sourceAI", "AI") },
            ]}
          />
        </div>
        <CollectionState
          status={status}
          loading={
            <div className="flex flex-col gap-2">
              <Skeleton className="h-8 w-full" />
              <Skeleton className="h-11 w-full" />
              <Skeleton className="h-11 w-full" />
            </div>
          }
          empty={
            <EmptyState
              icon="tags"
              title={t("collections.tags.emptyTitle", "No tags yet")}
              sentence={t(
                "collections.tags.empty",
                "Tags you add to assets, and tags image analysis finds, appear here.",
              )}
            />
          }
          filteredEmpty={{
            onClear: () => {
              setSearch("");
              setSourceFilter("all");
            },
            title: t("collections.tags.filteredEmptyTitle", "No tags match"),
            sentence: t("collections.tags.filteredEmptySentence", "No tag fits this search."),
          }}
          error={{
            message: localizeProblem(
              query.error,
              t,
              t("collections.tags.loadError", "Tags could not be loaded."),
            ),
            onRetry: () => void query.refetch(),
          }}
        >
          <Table aria-label={t("collections.sections.tags", "Tags")}>
            <TableHead>
              <TableRow>
                <TableHeaderCell sort={sortOf("name")} onSort={() => toggleSort("name")}>
                  {t("collections.tags.nameColumn", "Tag")}
                </TableHeaderCell>
                <TableHeaderCell width={120} hideBelow="sm">
                  {t("collections.tags.sourceColumn", "Source")}
                </TableHeaderCell>
                <TableHeaderCell
                  align="right"
                  width={96}
                  sort={sortOf("count")}
                  onSort={() => toggleSort("count")}
                >
                  {t("collections.tags.countColumn", "Assets")}
                </TableHeaderCell>
              </TableRow>
            </TableHead>
            <TableBody>
              {tags.map((tag) => (
                <TableRow key={`${tag.tag_id}:${tag.source}`}>
                  <TableCell>
                    <Link
                      className="font-medium"
                      to={`/collections/tags/${encodeTagKey({
                        tagName: tag.tag_name ?? "",
                        source: tag.source ?? "",
                      })}`}
                    >
                      {tag.tag_name}
                    </Link>
                  </TableCell>
                  <TableCell hideBelow="sm">
                    <Badge>
                      {tag.source === "zeroshot"
                        ? t("collections.tags.sourceAI", "AI")
                        : t("collections.tags.sourceManual", "Manual")}
                    </Badge>
                  </TableCell>
                  <TableCell numeric muted zero={(tag.asset_count ?? 0) === 0}>
                    {(tag.asset_count ?? 0).toLocaleString()}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
          {(query.data?.tags?.length ?? 0) >= TAG_LIMIT ? (
            <p className="text-caption text-fg-muted">
              {t("collections.tags.limited", {
                limit: TAG_LIMIT,
                defaultValue: "Showing the first {{limit}} tags. Search to narrow them.",
              })}
            </p>
          ) : null}
        </CollectionState>
      </Section>
    </LedgerPage>
  );
}
