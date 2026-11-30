import { Button, Skeleton } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";

/** Static placeholder while a widget's data loads; it keeps the body's size. */
export function LoadingState() {
  return (
    <div className="flex h-full flex-col gap-2" aria-hidden>
      <Skeleton className="min-h-0 flex-1" />
      <Skeleton className="h-4 w-2/3" />
    </div>
  );
}

export function ErrorState({ onRetry }: { onRetry?: () => void }) {
  const { t } = useI18n();
  return (
    <div role="alert" className="flex h-full flex-col items-start justify-center gap-2">
      <p className="text-body text-danger">
        {t("lumilio.widgets.state.error", "This result could not be loaded.")}
      </p>
      {onRetry && (
        <Button size="sm" onClick={onRetry}>
          {t("lumilio.widgets.state.retry", "Retry")}
        </Button>
      )}
    </div>
  );
}

export function EmptyState() {
  const { t } = useI18n();
  return (
    <div className="flex h-full items-center">
      <p className="text-body text-fg-muted">
        {t("lumilio.widgets.state.empty", "No assets in this result.")}
      </p>
    </div>
  );
}
