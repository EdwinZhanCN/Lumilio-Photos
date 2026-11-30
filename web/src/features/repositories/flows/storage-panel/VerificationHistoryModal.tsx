import { useEffect, useMemo, useState } from "react";
import { DefinitionList } from "@/components/ledger";
import { Alert, cx, Dialog, Skeleton } from "@lumilio/ui";
import type { components } from "@/lib/http-commons/schema";
import { useI18n } from "@/lib/i18n";
import {
  useRepositoryVerificationDetail,
  useRepositoryVerificationList,
} from "../../api/useRepositoryVerifications";
import { scanModeLabel, scanStatusLabel } from "./scanCopy";
import { formatDateTime } from "./storageTime";

type RepositoryScanRunDTO = components["schemas"]["dto.RepositoryScanRunDTO"];

function RunDetail({ run }: { run: RepositoryScanRunDTO }) {
  const { t, i18n } = useI18n();
  const locale = i18n.language;
  const number = (value: number | undefined) => (value ?? 0).toLocaleString(locale);

  return (
    <DefinitionList
      labelWidth={120}
      items={[
        {
          label: t("storagePanel.verificationHistory.fieldStatus", "Status"),
          value: scanStatusLabel(t, run.status),
        },
        {
          label: t("storagePanel.verificationHistory.fieldMode", "Mode"),
          value: scanModeLabel(t, run.mode),
        },
        {
          label: t("storagePanel.verificationHistory.fieldStarted", "Started"),
          value: run.started_at ? formatDateTime(run.started_at, locale) : null,
        },
        {
          label: t("storagePanel.verificationHistory.fieldFinished", "Finished"),
          value: run.finished_at ? formatDateTime(run.finished_at, locale) : null,
        },
        {
          label: t("storagePanel.verificationHistory.fieldSeen", "Assets seen"),
          value: number(run.seen),
        },
        {
          label: t("storagePanel.verificationHistory.fieldNew", "New"),
          value: number(run.new_entries),
        },
        {
          label: t("storagePanel.verificationHistory.fieldChanged", "Changed"),
          value: number(run.changed),
        },
        {
          label: t("storagePanel.verificationHistory.fieldErrors", "Read errors"),
          value: number(run.errors),
        },
        {
          label: t("storagePanel.verificationHistory.fieldOperation", "Operation"),
          value: run.operation_id ? (
            <span className="font-mono text-mono break-all">{run.operation_id}</span>
          ) : null,
        },
      ]}
    />
  );
}

/**
 * Scan history as a master and detail: the runs are a list on the left, the
 * selected run's facts fill the right. The list keeps its own scroll position
 * while the detail changes.
 */
export default function VerificationHistoryModal({
  repositoryId,
  repositoryName,
  isOpen,
  onClose,
}: {
  repositoryId: string;
  repositoryName: string;
  isOpen: boolean;
  onClose: () => void;
}) {
  const { t, i18n } = useI18n();
  const listQuery = useRepositoryVerificationList(repositoryId, isOpen);
  const runs = useMemo(() => listQuery.data?.scans ?? [], [listQuery.data?.scans]);
  const [selectedOperationId, setSelectedOperationId] = useState<string | undefined>(undefined);

  useEffect(() => {
    if (!isOpen || runs.length === 0) {
      setSelectedOperationId(undefined);
      return;
    }
    setSelectedOperationId((current) => {
      if (current && runs.some((run) => run.operation_id === current)) return current;
      return runs[0]?.operation_id;
    });
  }, [isOpen, runs]);

  const detailQuery = useRepositoryVerificationDetail(
    repositoryId,
    selectedOperationId,
    isOpen && Boolean(selectedOperationId),
  );

  const selectedRun =
    detailQuery.data ?? runs.find((run) => run.operation_id === selectedOperationId);

  return (
    <Dialog
      open={isOpen}
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      size="lg"
      title={t("storagePanel.verificationHistory.title", "Scan history")}
      description={repositoryName}
      cancelLabel={t("common.close", "Close")}
    >
      <div className="flex min-h-56 flex-col gap-4 sm:flex-row">
        <div className="max-h-56 shrink-0 overflow-y-auto sm:max-h-none sm:w-60">
          {listQuery.isLoading ? (
            <div className="flex flex-col gap-2" aria-busy="true">
              <Skeleton className="h-9 w-full" />
              <Skeleton className="h-9 w-full" />
              <Skeleton className="h-9 w-full" />
            </div>
          ) : listQuery.isError ? (
            <Alert tone="danger">
              {t(
                "storagePanel.verificationHistory.loadFailed",
                "Scan history could not be loaded.",
              )}
            </Alert>
          ) : runs.length === 0 ? (
            <p className="text-body text-fg-muted">
              {t("storagePanel.verificationHistory.empty", "No scans yet.")}
            </p>
          ) : (
            <ul className="flex flex-col gap-0.5">
              {runs.map((run) => {
                const operationId = run.operation_id ?? "";
                const selected = operationId === selectedOperationId;
                return (
                  <li key={operationId || run.created_at}>
                    <button
                      type="button"
                      aria-current={selected ? "true" : undefined}
                      onClick={() => setSelectedOperationId(operationId)}
                      className={cx(
                        "flex w-full cursor-pointer flex-col items-start rounded-md px-2.5 py-1.5 text-left transition-colors duration-fast hover:bg-hover",
                        selected && "bg-accent-soft text-accent-text hover:bg-accent-soft",
                      )}
                    >
                      <span className="text-body font-medium">
                        {scanStatusLabel(t, run.status) ?? "—"}
                      </span>
                      <span className="text-caption tabular-nums text-fg-subtle">
                        {formatDateTime(run.started_at ?? run.created_at, i18n.language)}
                      </span>
                    </button>
                  </li>
                );
              })}
            </ul>
          )}
        </div>
        <div className="min-w-0 flex-1">
          {selectedRun ? (
            <RunDetail run={selectedRun} />
          ) : detailQuery.isLoading ? (
            <div className="flex flex-col gap-2" aria-busy="true">
              <Skeleton className="h-4 w-40" />
              <Skeleton className="h-4 w-56" />
              <Skeleton className="h-4 w-48" />
            </div>
          ) : (
            <p className="text-body text-fg-muted">
              {t("storagePanel.verificationHistory.selectRun", "Select a scan to see its details.")}
            </p>
          )}
        </div>
      </div>
    </Dialog>
  );
}
