import type { ReactNode } from "react";
import { LedgerPage, PageHeader, TablePage } from "@/components/page";
import { CollectionState } from "@/components/collection";
import { useI18n } from "@/lib/i18n";

/**
 * A detail page while it loads or after it failed: the page grammar with a
 * static title and the shared collection states, so nothing shifts when the
 * data arrives.
 */
export default function MusicDetailStatus({
  title,
  status,
  onRetry,
  grammar = "table",
}: {
  title: ReactNode;
  status: "loading" | "error";
  onRetry?: () => void;
  grammar?: "table" | "ledger";
}) {
  const { t } = useI18n();
  const body = (
    <CollectionState
      status={status}
      empty={null}
      error={{
        message: t("music.detail.error", "This music item could not be loaded."),
        onRetry,
      }}
    >
      {null}
    </CollectionState>
  );
  const header = <PageHeader title={title} />;
  return grammar === "ledger" ? (
    <LedgerPage header={header}>{body}</LedgerPage>
  ) : (
    <TablePage header={header}>{body}</TablePage>
  );
}
