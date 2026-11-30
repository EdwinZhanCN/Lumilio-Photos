import { X } from "lucide-react";
import type { ReactNode } from "react";
import { Alert, Button, cx, Icon, Skeleton, Spinner, type IconName } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";

export interface EmptyStateProps {
  /** One tier-one icon at 32 px in `fg-faint`. It replaces illustration and is never boxed. */
  icon?: IconName;
  title: ReactNode;
  /** One sentence. */
  sentence?: ReactNode;
  /** At most one action. */
  action?: ReactNode;
  className?: string;
}

/** The one empty state: an optional icon, a title, one sentence, at most one action, left-aligned. */
export function EmptyState({ icon, title, sentence, action, className }: EmptyStateProps) {
  return (
    <div className={cx("flex max-w-md flex-col items-start gap-2 py-10", className)}>
      {icon ? <Icon name={icon} size={32} className="mb-1 text-fg-faint" /> : null}
      <h2 className="text-title">{title}</h2>
      {sentence ? <p className="text-body text-fg-muted">{sentence}</p> : null}
      {action ? <div className="pt-2">{action}</div> : null}
    </div>
  );
}

export type CollectionStatus = "loading" | "empty" | "filtered-empty" | "error" | "ready";

export interface CollectionStateProps {
  status: CollectionStatus;
  /** Shown while loading. Defaults to static skeleton rows. */
  loading?: ReactNode;
  /** An `EmptyState`: the collection holds nothing. */
  empty: ReactNode;
  /** Filters hide everything: says so and offers a way to clear them. */
  filteredEmpty?: { onClear: () => void; title?: ReactNode; sentence?: ReactNode };
  /** The load failed: a localized message and a retry path. */
  error: { message?: ReactNode; onRetry?: () => void };
  /** The collection, when ready. */
  children: ReactNode;
}

/**
 * Every collection renders through this, so loading, empty, filtered-empty,
 * and error are each designed once.
 */
export function CollectionState({
  status,
  loading,
  empty,
  filteredEmpty,
  error,
  children,
}: CollectionStateProps) {
  const { t } = useI18n();
  if (status === "ready") return <>{children}</>;
  if (status === "loading") {
    return (
      <div aria-busy="true" aria-label={t("common.loading", "Loading")}>
        {loading ?? (
          <div className="flex flex-col gap-2 py-2">
            <Skeleton className="h-4 w-40" />
            <Skeleton className="h-28 w-full" />
            <Skeleton className="h-28 w-full" />
          </div>
        )}
      </div>
    );
  }
  if (status === "empty") return <>{empty}</>;
  if (status === "filtered-empty") {
    return (
      <EmptyState
        title={filteredEmpty?.title ?? t("collectionState.filteredEmpty.title", "Nothing matches")}
        sentence={
          filteredEmpty?.sentence ??
          t("collectionState.filteredEmpty.sentence", "No assets match the current filters.")
        }
        action={
          filteredEmpty ? (
            <Button onClick={filteredEmpty.onClear}>
              {t("collectionState.filteredEmpty.clear", "Clear filters")}
            </Button>
          ) : undefined
        }
      />
    );
  }
  return (
    <Alert
      tone="danger"
      title={t("collectionState.error.title", "This could not be loaded.")}
      action={
        error.onRetry ? (
          <Button size="sm" onClick={error.onRetry}>
            {t("common.retry", "Retry")}
          </Button>
        ) : undefined
      }
    >
      {error.message}
    </Alert>
  );
}

export interface LoadMoreProps {
  /** `idle` more can be loaded; `pending` loading; `error` the last page failed. */
  status: "idle" | "pending" | "error";
  onLoadMore: () => void;
  errorMessage?: ReactNode;
  className?: string;
}

/** The end of a paginated collection: load more, pending, or failed with a retry. */
export function LoadMore({ status, onLoadMore, errorMessage, className }: LoadMoreProps) {
  const { t } = useI18n();
  return (
    <div className={cx("flex items-center gap-3 py-4", className)}>
      {status === "pending" ? (
        <span className="flex items-center gap-2 text-fg-muted">
          <Spinner label={null} />
          {t("common.loading", "Loading")}
        </span>
      ) : (
        <Button onClick={onLoadMore}>
          {status === "error"
            ? t("common.retry", "Retry")
            : t("collectionState.loadMore", "Load more")}
        </Button>
      )}
      {status === "error" ? (
        <span role="alert" className="text-caption text-danger">
          {errorMessage ?? t("collectionState.loadMoreFailed", "More could not be loaded.")}
        </span>
      ) : null}
    </div>
  );
}

export interface FilterChip {
  key: string;
  label: ReactNode;
  onRemove: () => void;
  /** Accessible name of the remove control ("Remove filter: Camera X-T5"). */
  removeLabel: string;
}

export interface FilterChipsProps {
  chips: FilterChip[];
  onClearAll?: () => void;
  className?: string;
}

/** Applied filters as removable chips. Renders nothing when there are none. */
export function FilterChips({ chips, onClearAll, className }: FilterChipsProps) {
  const { t } = useI18n();
  if (chips.length === 0) return null;
  return (
    <div className={cx("flex flex-wrap items-center gap-1.5", className)}>
      {chips.map((chip) => (
        <span
          key={chip.key}
          className="inline-flex h-7 items-center gap-1 rounded-md border border-border-strong pr-1 pl-2 text-caption text-fg"
        >
          {chip.label}
          <button
            type="button"
            aria-label={chip.removeLabel}
            onClick={chip.onRemove}
            className="inline-flex size-5 cursor-pointer items-center justify-center rounded-sm text-fg-subtle transition-colors duration-fast hover:bg-hover hover:text-fg [&_svg]:size-3"
          >
            <X />
          </button>
        </span>
      ))}
      {onClearAll && chips.length > 1 ? (
        <Button variant="ghost" size="sm" onClick={onClearAll}>
          {t("collectionState.filteredEmpty.clear", "Clear filters")}
        </Button>
      ) : null}
    </div>
  );
}
