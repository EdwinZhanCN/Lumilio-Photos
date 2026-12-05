import { useMemo, useState } from "react";
import { ErrorBoundary } from "react-error-boundary";
import { Alert, Button, SegmentedControl, Skeleton } from "@lumilio/ui";
import { CollectionState, EmptyState, LoadMore } from "@/components/collection";
import { WorkbenchPage } from "@/components/page";
import { useBreadcrumbs } from "@/components/breadcrumbs";
import { useBrowseScope } from "@/features/repositories";
import { localizeAPIProblem } from "@/lib/http-commons/problem";
import { useI18n } from "@/lib/i18n.tsx";
import type { DuplicateStatus } from "@/lib/duplicates/types";
import { formatBytes } from "@/lib/utils/formatters";
import { useDuplicateGroupList, useDuplicateSummary } from "../../api/useDuplicates";
import { ScopeSelect } from "../../components/ScopeSelect";
import { DuplicateSet } from "../duplicates/DuplicateSet";

function DuplicatesContent() {
  const { t } = useI18n();
  useBreadcrumbs([
    { label: t("collections.sections.utilities", "Utilities"), to: "/collections/utilities" },
    { label: t("duplicates.pageTitle", "Duplicates") },
  ]);
  const { scopedRepositoryId, repositories, getRepositoryLabel } = useBrowseScope();
  const [status, setStatus] = useState<DuplicateStatus>("pending");
  const summaryQuery = useDuplicateSummary(scopedRepositoryId);
  const groupQuery = useDuplicateGroupList({ repositoryId: scopedRepositoryId, status });
  const summary = summaryQuery.data;
  const unknown = t("home.errors.unknown", "An unknown error occurred.");

  const repositoryNames = useMemo(
    () =>
      new Map(repositories.map((repository) => [repository.id, getRepositoryLabel(repository)])),
    [getRepositoryLabel, repositories],
  );

  // Only numbers the API provides: the sentence says what was found, and says
  // what it could free only while the Server reports a size.
  const sentence = (() => {
    if (!summary) return null;
    if (status === "merged") {
      return summary.merged_groups
        ? t("duplicates.sentence.merged", {
            count: summary.merged_groups,
            defaultValue: "{{count}} sets were merged.",
          })
        : null;
    }
    if (status === "dismissed") {
      return summary.dismissed_groups
        ? t("duplicates.sentence.dismissed", {
            count: summary.dismissed_groups,
            defaultValue: "{{count}} sets were dismissed.",
          })
        : null;
    }
    const sets = summary.pending_groups ?? 0;
    if (sets === 0) return null;
    return summary.recoverable_bytes
      ? t("duplicates.sentence.free", {
          count: sets,
          size: formatBytes(summary.recoverable_bytes, 1),
          defaultValue: "{{count}} sets could free {{size}}.",
        })
      : t("duplicates.sentence.found", {
          count: sets,
          defaultValue: "{{count}} sets of duplicates were found.",
        });
  })();

  const collectionStatus = groupQuery.isLoading
    ? "loading"
    : groupQuery.isError
      ? "error"
      : groupQuery.groups.length === 0
        ? "empty"
        : "ready";

  const bar = (
    <div className="flex min-h-12 flex-wrap items-center gap-x-3 gap-y-2 border-b border-border px-4 py-2">
      <h1 className="shrink-0 text-page">{t("duplicates.pageTitle", "Duplicates")}</h1>
      <div className="ml-auto flex items-center gap-1.5">
        <ScopeSelect />
        <SegmentedControl
          size="sm"
          aria-label={t("duplicates.filters.status", "Status")}
          value={status}
          onValueChange={(next) => setStatus(next as DuplicateStatus)}
          options={[
            { value: "pending", label: t("duplicates.filters.pending", "Pending") },
            { value: "merged", label: t("duplicates.filters.merged", "Merged") },
            { value: "dismissed", label: t("duplicates.filters.dismissed", "Dismissed") },
          ]}
        />
      </div>
    </div>
  );

  return (
    <WorkbenchPage surround="page" bar={bar}>
      <div className="relative h-full min-h-96 overflow-y-auto">
        <div className="flex flex-col gap-6 px-6 py-6">
          {summaryQuery.isError ? (
            <Alert
              tone="warning"
              action={
                <Button size="sm" onClick={() => void summaryQuery.refetch()}>
                  {t("common.retry", "Retry")}
                </Button>
              }
            >
              {t("duplicates.summaryLoadError", {
                message: localizeAPIProblem(summaryQuery.error, t, unknown),
                defaultValue: "The totals could not be loaded. {{message}}",
              })}
            </Alert>
          ) : summaryQuery.isPending ? (
            <Skeleton className="h-5 w-64" />
          ) : sentence ? (
            <p role="status" className="text-body text-fg-muted">
              {sentence}
            </p>
          ) : null}

          <CollectionState
            status={collectionStatus}
            loading={
              <div className="flex gap-4">
                {Array.from({ length: 3 }).map((_, index) => (
                  <Skeleton key={index} className="h-50 w-64 shrink-0 rounded-none" />
                ))}
              </div>
            }
            empty={
              <EmptyState
                icon="duplicates"
                title={t("duplicates.emptyTitle", "No duplicates were found.")}
                sentence={
                  status === "pending" && summary && summary.last_detected_at == null
                    ? t(
                        "duplicates.noScanYet",
                        "Duplicates are found when a Repository is scanned.",
                      )
                    : t(
                        "duplicates.emptyDescription",
                        "Every asset in the selected Repositories is one of a kind.",
                      )
                }
              />
            }
            error={{
              message: localizeAPIProblem(groupQuery.error, t, unknown),
              onRetry: () => void groupQuery.refetch(),
            }}
          >
            <div className="flex flex-col gap-6">
              {groupQuery.groups.map((group) => (
                <DuplicateSet
                  key={group.group_id}
                  group={group}
                  status={status}
                  repositoryName={
                    group.repository_id ? (repositoryNames.get(group.repository_id) ?? null) : null
                  }
                />
              ))}
              {groupQuery.hasNextPage || groupQuery.isFetchNextPageError ? (
                <LoadMore
                  status={
                    groupQuery.isFetchingNextPage
                      ? "pending"
                      : groupQuery.isFetchNextPageError
                        ? "error"
                        : "idle"
                  }
                  onLoadMore={() => void groupQuery.fetchNextPage()}
                />
              ) : null}
            </div>
          </CollectionState>
        </div>
      </div>
    </WorkbenchPage>
  );
}

export default function Duplicates() {
  const { t } = useI18n();
  return (
    <ErrorBoundary
      fallbackRender={() => (
        <div className="px-6 py-6">
          <Alert
            tone="danger"
            title={t("assets.errorFallback.something_went_wrong", "Something went wrong")}
          >
            {t("duplicates.crash", "The review could not be shown. Reload the page to try again.")}
          </Alert>
        </div>
      )}
    >
      <DuplicatesContent />
    </ErrorBoundary>
  );
}
