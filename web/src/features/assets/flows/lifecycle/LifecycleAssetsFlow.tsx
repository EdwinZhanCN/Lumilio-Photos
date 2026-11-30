import { useCallback, useMemo, useState } from "react";
import { useParams } from "react-router-dom";
import { RotateCcw, ShieldCheck, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { Button, ConfirmDialog } from "@lumilio/ui";
import { AssetBrowserScope } from "../browse/selection/AssetBrowserScope";
import { AssetBrowser } from "../browse/AssetBrowser";
import type { AssetsBulkActionContext, AssetsBulkActionItem } from "@/lib/assets/bulkActions";
import { WorkerProvider } from "@/contexts/WorkerProvider";
import { useBreadcrumbs } from "@/components/breadcrumbs";
import { useMessage } from "@/features/notifications";
import { useAssetLifecycle } from "@/lib/assets/useAssetLifecycle";
import {
  missingLabel,
  trashLabel,
  permanentDeleteLabel,
  removeMissingLabel,
  emptyTrashLabel,
} from "@/lib/assets/lifecycleCopy";
import { localizeAPIProblem } from "@/lib/http-commons/problem";
import { $api } from "@/lib/http-commons/queryClient";
import { useI18n } from "@/lib/i18n";
import TrashHoldNotice, { useTrashHolds } from "./TrashHoldNotice";

const HIDDEN_ACTIONS = [
  "set-rating",
  "set-liked",
  "stack-selected",
  "add-tags",
  "add-to-album",
  "download",
  "delete-assets",
] as const;

/** How long the Undo toast of a restore stays. */
const UNDO_TOAST_MS = 8000;

/** How many assets the view holds in this lifecycle state, in the scope the whole-view command acts on. */
function useLifecycleCount(state: "missing" | "trashed", repositoryId?: string) {
  const query = $api.useQuery(
    "post",
    "/api/v1/assets/list",
    {
      body: {
        filter: { lifecycle_state: state, repository_id: repositoryId },
        pagination: { limit: 1, offset: 0 },
        stack_mode: "expanded",
      },
    },
    { staleTime: 5_000 },
  );
  return query.data?.total_visible ?? 0;
}

export default function LifecycleAssetsFlow({ state }: { state: "missing" | "trashed" }) {
  const { repositoryId } = useParams<{ repositoryId: string }>();
  const { t } = useI18n();
  const showMessage = useMessage();
  const lifecycle = useAssetLifecycle();
  const [confirmAll, setConfirmAll] = useState(false);
  const isTrash = state === "trashed";
  const holds = useTrashHolds(isTrash ? repositoryId : undefined);
  const heldIds = useMemo(
    () => new Set(isTrash ? (holds.data?.asset_ids ?? []) : []),
    [holds.data?.asset_ids, isTrash],
  );
  const title = isTrash ? trashLabel(t) : missingLabel(t);
  const [running, setRunning] = useState(false);
  const total = useLifecycleCount(state, repositoryId);
  const basePath = repositoryId
    ? `/storage/${repositoryId}/${isTrash ? "trash" : "missing"}`
    : "/collections/trash";
  useBreadcrumbs([
    { label: t("sidebar.home", "Home"), to: "/" },
    ...(repositoryId
      ? [{ label: t("storagePanel.title", "Storage"), to: "/storage" }]
      : [
          { label: t("sidebar.collections", "Collections"), to: "/collections" },
          { label: t("collections.sections.utilities", "Utilities"), to: "/collections/utilities" },
        ]),
    { label: title },
  ]);
  const irreversibleCopy = isTrash
    ? t(
        "assets.lifecycle.permanentWarning",
        "All trashed copies of the selected assets will be permanently deleted from disk. Assets with no remaining copy and their metadata will be removed. This cannot be undone.",
      )
    : t(
        "assets.lifecycle.missingWarning",
        "Missing entries will be removed. Assets with no remaining copy and their metadata will be removed. No files are deleted. If a file returns later, it is imported as new.",
      );
  const failedCopy = t(
    "assets.lifecycle.actionFailed",
    "The lifecycle action could not be completed.",
  );
  const runAll = async () => {
    if (running) return;
    setRunning(true);
    try {
      if (isTrash)
        await lifecycle.emptyTrash.mutateAsync({
          body: { repository_id: repositoryId, confirm: true },
        });
      else if (repositoryId)
        await lifecycle.removeMissing.mutateAsync({
          body: { repository_id: repositoryId, confirm: true },
        });
      setConfirmAll(false);
      showMessage("success", t("assets.lifecycle.actionComplete", "Action completed."));
    } catch (error) {
      showMessage("error", localizeAPIProblem(error, t, failedCopy));
    } finally {
      setRunning(false);
    }
  };
  const bulkActions = useCallback(
    (context: AssetsBulkActionContext): AssetsBulkActionItem[] => {
      const actions: AssetsBulkActionItem[] = [];
      if (isTrash)
        actions.push({
          id: "restore-assets",
          label: t("assets.trash.bulkActions.restore.label", { count: context.affectedAssetCount }),
          icon: <RotateCcw size={16} />,
          // Restoring is reversible: it happens at once and the toast carries Undo.
          onRun: async ({ selectedAssetIds, clearSelection }) => {
            try {
              const result = await lifecycle.restore.mutateAsync({
                body: { asset_ids: selectedAssetIds },
              });
              clearSelection();
              toast.success(
                t("assets.trash.messages.restoreSuccess", { count: selectedAssetIds.length }),
                {
                  duration: UNDO_TOAST_MS,
                  action: {
                    label: t("assets.assetsPageHeader.undo", "Undo"),
                    onClick: () => {
                      lifecycle.trash
                        .mutateAsync({ body: { asset_ids: selectedAssetIds } })
                        .catch((error: unknown) =>
                          showMessage("error", localizeAPIProblem(error, t, failedCopy)),
                        );
                    },
                  },
                },
              );
              if (result.renamed?.length)
                showMessage(
                  "info",
                  t(
                    "assets.lifecycle.restoredNames",
                    "Occupied paths were preserved. Restored files: {{paths}}",
                    { paths: result.renamed.map((file) => file.restored_path).join(", ") },
                  ),
                );
            } catch (error) {
              showMessage("error", localizeAPIProblem(error, t, failedCopy));
              throw error;
            }
          },
        });
      if (isTrash && context.selectedAssetIds.some((id) => heldIds.has(id)))
        actions.push({
          id: "accept-retention",
          label: t("assets.trash.holds.acceptSelected", "Keep with normal retention"),
          icon: <ShieldCheck size={16} />,
          requiresConfirmation: true,
          confirmationTitle: t("assets.trash.holds.acceptSelected", "Keep with normal retention"),
          confirmationMessage: t(
            "assets.trash.holds.acceptSelectedWarning",
            "The selected held files will be deleted permanently when the normal retention runs out, counted from now. You can still restore them until then.",
          ),
          onRun: async ({ selectedAssetIds, clearSelection }) => {
            try {
              const result = await lifecycle.acceptRetention.mutateAsync({
                body: {
                  asset_ids: selectedAssetIds.filter((id) => heldIds.has(id)),
                  confirm: true,
                },
              });
              clearSelection();
              showMessage(
                "success",
                t(
                  "assets.trash.holds.accepted",
                  "{{count}} files now follow the normal retention.",
                  {
                    count: result.entries ?? 0,
                  },
                ),
              );
            } catch (error) {
              showMessage("error", localizeAPIProblem(error, t, failedCopy));
              throw error;
            }
          },
        });
      actions.push({
        id: isTrash ? "delete-permanently" : "remove-missing",
        label: isTrash ? permanentDeleteLabel(t) : removeMissingLabel(t),
        icon: <Trash2 size={16} />,
        tone: "danger",
        requiresConfirmation: true,
        confirmationTitle: isTrash
          ? t("assets.lifecycle.deleteTitle", {
              count: context.affectedAssetCount,
              defaultValue: "Delete {{count}} assets permanently?",
            })
          : undefined,
        confirmationMessage: irreversibleCopy,
        onRun: async ({ selectedAssetIds, clearSelection }) => {
          try {
            if (isTrash)
              await lifecycle.permanentlyDelete.mutateAsync({
                body: { asset_ids: selectedAssetIds, confirm: true },
              });
            else
              await lifecycle.removeMissing.mutateAsync({
                body: { asset_ids: selectedAssetIds, confirm: true },
              });
            clearSelection();
            showMessage("success", t("assets.lifecycle.actionComplete", "Action completed."));
          } catch (error) {
            showMessage("error", localizeAPIProblem(error, t, failedCopy));
            throw error;
          }
        },
      });
      return actions;
    },
    [failedCopy, heldIds, irreversibleCopy, isTrash, lifecycle, showMessage, t],
  );

  // The retention period belongs to the Server's configuration and is exposed
  // only inside a delete preview, so the sentence states what is true without a number.
  const facts = isTrash
    ? t(
        "assets.lifecycle.trashRetention",
        "Trashed assets can be restored until the retention period ends, then they are deleted permanently.",
      )
    : t(
        "assets.lifecycle.missingHelp",
        "Metadata is kept. Missing assets return automatically when their files are found by a scan.",
      );
  const wholeViewAction = isTrash ? emptyTrashLabel(t) : removeMissingLabel(t);
  const canActOnAll = total > 0 && (isTrash || Boolean(repositoryId));

  return (
    <AssetBrowserScope
      scopeId={`assets:${state}:${repositoryId ?? "all"}`}
      basePath={basePath}
      defaultSelectionMode="multiple"
    >
      <WorkerProvider>
        <AssetBrowser
          title={title}
          facts={facts}
          constraint={{ lifecycle_state: state, repository_id: repositoryId }}
          viewKey={`assets:${state}:${repositoryId ?? "all"}`}
          bulkActions={bulkActions}
          hiddenBulkActions={HIDDEN_ACTIONS}
          searchEnabled={false}
          emptyState={
            isTrash
              ? {
                  icon: "trash" as const,
                  title: t("assets.trash.emptyTitle"),
                  sentence: t("assets.trash.emptyDescription"),
                }
              : {
                  title: t("assets.lifecycle.missingEmpty", "No missing assets"),
                  sentence: t(
                    "assets.lifecycle.missingEmptyHelp",
                    "Files found again by a scan return automatically.",
                  ),
                }
          }
          headerActions={
            canActOnAll ? (
              <Button variant="outline" size="sm" onClick={() => setConfirmAll(true)}>
                {wholeViewAction}
              </Button>
            ) : null
          }
          hero={isTrash ? <TrashHoldNotice repositoryId={repositoryId} /> : null}
        />
        <ConfirmDialog
          open={confirmAll}
          onOpenChange={setConfirmAll}
          title={
            isTrash
              ? t("assets.lifecycle.emptyTitle", {
                  count: total,
                  defaultValue: "Delete {{count}} assets permanently?",
                })
              : t("assets.lifecycle.removeMissingTitle", {
                  count: total,
                  defaultValue: "Remove {{count}} missing assets?",
                })
          }
          description={
            <>
              {!repositoryId ? (
                <span className="mb-2 block font-medium">
                  {t("assets.lifecycle.allRepositories", "All Repositories")}
                </span>
              ) : null}
              {isTrash
                ? t(
                    "assets.lifecycle.emptyWarning",
                    "All trashed files in this scope will be permanently deleted, including trashed copies of active assets. Other copies are kept. Assets with no remaining entry and their metadata are removed. This cannot be undone.",
                  )
                : irreversibleCopy}
            </>
          }
          confirmLabel={
            isTrash
              ? t("assets.lifecycle.emptyConfirm", {
                  count: total,
                  defaultValue: "Delete {{count}} assets",
                })
              : t("assets.lifecycle.removeMissingConfirm", {
                  count: total,
                  defaultValue: "Remove {{count}} assets",
                })
          }
          tone="danger"
          pending={running}
          onConfirm={() => void runAll()}
        />
      </WorkerProvider>
    </AssetBrowserScope>
  );
}
