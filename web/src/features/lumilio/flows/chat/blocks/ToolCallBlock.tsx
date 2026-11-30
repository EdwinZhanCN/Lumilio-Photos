import { Ban, Check, TriangleAlert, X } from "lucide-react";
import { cx, Disclosure, Spinner } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";
import type { ToolBlock } from "../../../model/chatTypes";

interface ToolCallBlockProps {
  block: ToolBlock;
}

/** One tool execution as a status line: a spinner while running, the result
 * summary on success, the typed error (with its recovery hint) on failure.
 * An empty result set is said plainly rather than shown as success. */
export function ToolCallBlock({ block }: ToolCallBlockProps) {
  const { t } = useI18n();

  const isEmptyResult =
    block.status === "success" && block.refId !== undefined && block.count === 0;

  const summary = isEmptyResult
    ? t("lumilio.tools.emptyResult", "No matching assets")
    : block.status === "cancelled"
      ? t("lumilio.tools.cancelled", "Stopped")
      : (block.message ?? block.error?.message);

  const fallback =
    block.status === "running"
      ? t("lumilio.tools.running", "Working on it.")
      : block.status === "success"
        ? t("lumilio.tools.done", "Done.")
        : block.status === "error"
          ? t("lumilio.tools.failed", "This step failed.")
          : null;

  const icon =
    block.status === "running" ? (
      <Spinner size={12} label={null} />
    ) : block.status === "error" ? (
      <X className="size-3 shrink-0" aria-hidden />
    ) : block.status === "cancelled" ? (
      <Ban className="size-3 shrink-0" aria-hidden />
    ) : isEmptyResult ? (
      <TriangleAlert className="size-3 shrink-0" aria-hidden />
    ) : (
      <Check className="size-3 shrink-0" aria-hidden />
    );

  const tone =
    block.status === "error"
      ? "text-danger"
      : isEmptyResult
        ? "text-warning"
        : "text-fg-muted";

  const line = (
    <span className={cx("inline-flex min-w-0 items-center gap-1.5 text-caption", tone)}>
      {icon}
      <span className="min-w-0 truncate">{summary ?? fallback}</span>
      {block.count !== undefined && block.count > 0 && (
        <span className="shrink-0 text-fg-subtle tabular-nums">{block.count}</span>
      )}
    </span>
  );

  const hasDetail = Boolean(block.error?.hint || block.error?.code || block.refId);
  if (!hasDetail) return <div className="my-2">{line}</div>;

  return (
    <Disclosure title={line} className="my-1">
      <div className="space-y-1 pl-5 text-caption text-fg-muted">
        {block.error && <p>{block.error.hint ?? block.error.message}</p>}
        {block.refId && (
          <p>
            {t("lumilio.tools.resultSet", "Result set")}{" "}
            <span className="text-fg-subtle tabular-nums">{block.count}</span>
          </p>
        )}
      </div>
    </Disclosure>
  );
}
