import { Download, Trash2 } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router-dom";
import { DefinitionList, Group, Row } from "@/components/ledger";
import { Alert, Button, ConfirmDialog, Dialog, MenuItem, Skeleton } from "@lumilio/ui";
import { useMessage } from "@/features/notifications";
import { localizeAPIProblem } from "@/lib/http-commons/problem";
import { useI18n } from "@/lib/i18n";
import { formatBytes } from "@/lib/utils/formatters";
import {
  exportRecoveryItem,
  recoveryItemFilename,
  useDeleteRecoveryItem,
  useRepositoryRecovery,
  type RepositoryRecoveryItem,
} from "../../api/useRepositoryRecovery";
import { recoveryClassLabel, recoveryDispositionLabel } from "./recoveryCopy";
import { formatDateTime } from "./storageTime";

type Props = {
  repositoryId: string;
  repositoryName: string;
  isOpen: boolean;
  onClose: () => void;
};

/**
 * The private state a Repository carried into its registration, by class:
 * held Trash (decided in the Trash view), Studio records attached or awaiting
 * review, unfinished uploads and unknown files kept for export. Every change
 * here is an explicit decision on one item: export leaves it in place, delete
 * removes it and is recorded in the receipt. Nothing expires on its own.
 */
export default function RecoveryInventoryModal({
  repositoryId,
  repositoryName,
  isOpen,
  onClose,
}: Props) {
  const { t, i18n } = useI18n();
  const showMessage = useMessage();
  const inventory = useRepositoryRecovery(repositoryId, isOpen);
  const deleteItem = useDeleteRecoveryItem(repositoryId);
  const [pendingDelete, setPendingDelete] = useState<RepositoryRecoveryItem | null>(null);
  const [deleteFailure, setDeleteFailure] = useState<string | null>(null);
  const [exporting, setExporting] = useState<string | null>(null);

  const items = inventory.data?.items ?? [];
  const receipts = inventory.data?.receipts ?? [];
  const held = inventory.data?.trash?.held_count ?? 0;
  const failedCopy = t(
    "storagePanel.recovery.actionFailed",
    "The recovery action could not be completed.",
  );

  const runExport = async (item: RepositoryRecoveryItem) => {
    if (!item.id) return;
    setExporting(item.id);
    try {
      await exportRecoveryItem(repositoryId, item);
    } catch (error) {
      showMessage("error", localizeAPIProblem(error, t, failedCopy));
    } finally {
      setExporting(null);
    }
  };

  const confirmDelete = async () => {
    if (!pendingDelete?.id || deleteItem.isPending) return;
    setDeleteFailure(null);
    try {
      await deleteItem.mutateAsync({
        params: { path: { id: repositoryId, item: pendingDelete.id } },
      });
      showMessage(
        "success",
        t("storagePanel.recovery.deleted", "{{name}} was deleted.", {
          name: recoveryItemFilename(pendingDelete),
        }),
      );
      setPendingDelete(null);
    } catch (error) {
      setDeleteFailure(localizeAPIProblem(error, t, failedCopy));
    }
  };

  return (
    <>
      <Dialog
        open={isOpen}
        onOpenChange={(open) => {
          if (!open) onClose();
        }}
        size="lg"
        title={t("storagePanel.recovery.title", "Recovery inventory")}
        description={t(
          "storagePanel.recovery.intro",
          "Files that {{name}} brought along from an earlier registration. Nothing here is deleted or expired until you decide.",
          { name: repositoryName },
        )}
        cancelLabel={t("common.close", "Close")}
      >
        {inventory.isPending ? (
          <div className="flex flex-col gap-2" aria-busy="true">
            <Skeleton className="h-4 w-48" />
            <Skeleton className="h-11 w-full" />
            <Skeleton className="h-11 w-full" />
          </div>
        ) : inventory.isError ? (
          <Alert
            tone="danger"
            action={
              <Button size="sm" onClick={() => void inventory.refetch()}>
                {t("common.retry", "Retry")}
              </Button>
            }
          >
            {localizeAPIProblem(
              inventory.error,
              t,
              t("storagePanel.recovery.loadFailed", "The recovery inventory could not be loaded."),
            )}
          </Alert>
        ) : (
          <div className="flex flex-col gap-4">
            <DefinitionList
              labelWidth={128}
              items={[
                {
                  label: t("storagePanel.recovery.heldTrash", "Held in Trash"),
                  value:
                    held > 0 ? (
                      <Link
                        className="text-accent-text hover:underline"
                        to={`/storage/${repositoryId}/trash`}
                      >
                        {t(
                          "storagePanel.recovery.heldTrashValue",
                          "{{count}} files, decide in Trash",
                          { count: held },
                        )}
                      </Link>
                    ) : (
                      t("storagePanel.recovery.none", "None")
                    ),
                },
                ...receipts.map((receipt, index) => ({
                  label:
                    receipts.length > 1
                      ? t("storagePanel.recovery.receiptNumbered", "Receipt {{number}}", {
                          number: index + 1,
                        })
                      : t("storagePanel.recovery.receipt", "Receipt"),
                  value: formatDateTime(receipt.recorded_at, i18n.language),
                })),
              ]}
            />

            {items.length === 0 ? (
              <p className="text-body text-fg-muted">
                {t("storagePanel.recovery.empty", "No preserved files need a decision.")}
              </p>
            ) : (
              <Group
                aria-label={t("storagePanel.recovery.title", "Recovery inventory")}
                columns={[
                  {
                    label: t("storagePanel.recovery.column.kept", "Kept as"),
                    width: 136,
                  },
                  {
                    label: t("storagePanel.recovery.column.size", "Size"),
                    align: "right",
                    width: 80,
                  },
                ]}
                nameLabel={t("storagePanel.recovery.column.file", "File")}
              >
                {items.map((item) => {
                  const actions = item.actions ?? [];
                  const name = recoveryItemFilename(item);
                  return (
                    <Row
                      key={item.id}
                      name={name}
                      description={[recoveryClassLabel(t, item.class), item.detail]
                        .filter(Boolean)
                        .join(". ")}
                      cells={[
                        recoveryDispositionLabel(t, item.disposition),
                        item.size ? formatBytes(item.size, 1) : null,
                      ]}
                      action={
                        actions.includes("export") ? (
                          <Button
                            size="sm"
                            leadingIcon={<Download />}
                            pending={exporting === item.id}
                            onClick={() => void runExport(item)}
                            aria-label={t("storagePanel.recovery.exportItem", "Export {{name}}", {
                              name,
                            })}
                          >
                            {t("storagePanel.recovery.export", "Export")}
                          </Button>
                        ) : undefined
                      }
                      menuLabel={t("storagePanel.actionsFor", "Actions for {{name}}", { name })}
                      menu={
                        actions.includes("delete") ? (
                          <MenuItem
                            danger
                            icon={<Trash2 aria-hidden />}
                            onSelect={() => {
                              setDeleteFailure(null);
                              setPendingDelete(item);
                            }}
                          >
                            {t("storagePanel.recovery.deleteItem", "Delete {{name}}", { name })}
                          </MenuItem>
                        ) : undefined
                      }
                    />
                  );
                })}
              </Group>
            )}
          </div>
        )}
      </Dialog>
      <ConfirmDialog
        open={pendingDelete !== null}
        onOpenChange={(open) => {
          if (!open) setPendingDelete(null);
        }}
        title={t("storagePanel.recovery.deleteTitle", "Delete {{name}} from disk?", {
          name: pendingDelete ? recoveryItemFilename(pendingDelete) : "",
        })}
        description={t(
          "storagePanel.recovery.deleteWarning",
          "This cannot be undone. Export it first if you may still need it.",
        )}
        confirmLabel={t("storagePanel.recovery.confirmDelete", "Delete {{name}}", {
          name: pendingDelete ? recoveryItemFilename(pendingDelete) : "",
        })}
        tone="danger"
        pending={deleteItem.isPending}
        error={deleteFailure ? <Alert tone="danger">{deleteFailure}</Alert> : undefined}
        onConfirm={() => void confirmDelete()}
      />
    </>
  );
}
