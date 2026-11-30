import { useEffect, useRef, useState } from "react";
import { Download, RefreshCw } from "lucide-react";
import {
  Alert,
  Button,
  ConfirmDialog,
  Input,
  MenuItem,
  MenuSeparator,
  Select,
  Skeleton,
  Switch,
} from "@lumilio/ui";
import { Section } from "@/components/page";
import { Group, Row, Timestamp } from "@/components/ledger";
import { useI18n } from "@/lib/i18n.tsx";
import { localizeProblem, localizeProblemReference } from "@/lib/http-commons/problem";
import { formatBytes } from "@/lib/utils/formatters";
import { useSystemSettings, useUpdateSystemSettings } from "../../api/useSystemSettings";
import {
  downloadBackup,
  useBackups,
  useCreateBackup,
  useDeleteBackup,
  useRestoreBackup,
  useLatestRestoreOperation,
  useRestoreOperation,
} from "../../api/useBackups";
import {
  clearRestoreOperationID,
  readRestoreOperationID,
  saveRestoreOperationID,
} from "../../state/restoreOperation";

const intervalPresets = [6, 12, 24, 48, 168];

/** Settings, Server: the automatic database-backup schedule and retention, plus the
 * dump list (create now, download, restore, delete). Restore is observed as
 * a durable operation because the Server restarts between file-swap phases. */
export default function BackupSection() {
  const { t } = useI18n();
  const settingsQuery = useSystemSettings();
  const updateSettings = useUpdateSystemSettings();

  // Poll the list briefly after "back up now": the dump appears when the
  // background job finishes.
  const [pollUntil, setPollUntil] = useState(0);
  const backupsQuery = useBackups(Date.now() < pollUntil);
  const createBackup = useCreateBackup();
  const deleteBackup = useDeleteBackup();
  const restoreBackup = useRestoreBackup();
  const [restoreOperationID, setRestoreOperationID] = useState<string | null>(
    readRestoreOperationID,
  );
  const latestRestoreQuery = useLatestRestoreOperation(!restoreOperationID);
  const restoreOperationQuery = useRestoreOperation(restoreOperationID);

  // The entry whose irreversible action awaits its confirmation dialog.
  const [confirming, setConfirming] = useState<{
    name: string;
    action: "delete" | "restore";
  } | null>(null);
  const [error, setError] = useState<string | null>(null);
  const downloadBusy = useRef(false);
  const reloadScheduled = useRef(false);
  const restoring = Boolean(restoreOperationID) || restoreBackup.isPending;

  const backup = settingsQuery.data?.backup;
  const backups = backupsQuery.data?.backups ?? [];
  const restoreOperation = restoreOperationQuery.data;

  useEffect(() => {
    const latest = latestRestoreQuery.data;
    if (
      restoreOperationID ||
      !latest ||
      latest.status === "completed" ||
      latest.status === "rolled_back" ||
      latest.status === "failed"
    ) {
      return;
    }
    saveRestoreOperationID(latest.id);
    setRestoreOperationID(latest.id);
  }, [latestRestoreQuery.data, restoreOperationID]);

  useEffect(() => {
    if (!restoreOperationID || !restoreOperation) return;
    switch (restoreOperation.status) {
      case "completed":
        if (!reloadScheduled.current) {
          reloadScheduled.current = true;
          clearRestoreOperationID();
          window.setTimeout(() => window.location.reload(), 750);
        }
        break;
      case "rolled_back":
      case "failed":
        clearRestoreOperationID();
        setRestoreOperationID(null);
        setError(
          localizeProblemReference(
            restoreOperation.problem,
            t,
            t("settings.serverSettings.backup.restoreFailed", {
              defaultValue: "Restore failed. The previous database remains active.",
            }),
          ),
        );
        break;
      default:
        break;
    }
  }, [restoreOperation, restoreOperationID, t]);

  const patchBackup = (patch: {
    enabled?: boolean;
    interval_hours?: number;
    keep_last?: number;
  }) => {
    setError(null);
    updateSettings.mutate({ body: { backup: patch } });
  };

  const onCreate = () => {
    setError(null);
    createBackup.mutate({}, { onSuccess: () => setPollUntil(Date.now() + 30_000) });
  };

  const onDownload = async (name: string) => {
    if (downloadBusy.current) return;
    downloadBusy.current = true;
    setError(null);
    try {
      await downloadBackup(name);
    } catch {
      setError(
        t("settings.serverSettings.backup.downloadFailed", { defaultValue: "Download failed." }),
      );
    } finally {
      downloadBusy.current = false;
    }
  };

  const onConfirmedAction = () => {
    const name = confirming?.name ?? "";
    if (confirming?.action === "delete") {
      setConfirming(null);
      deleteBackup.mutate(
        { params: { path: { name } } },
        {
          onError: () =>
            setError(
              t("settings.serverSettings.backup.deleteFailed", { defaultValue: "Delete failed." }),
            ),
        },
      );
      return;
    }
    setConfirming(null);
    setError(null);
    restoreBackup.mutate(name, {
      onSuccess: (operation) => {
        saveRestoreOperationID(operation.id);
        setRestoreOperationID(operation.id);
      },
      onError: (cause) => {
        setError(
          localizeProblem(
            cause,
            t,
            t("settings.serverSettings.backup.restoreFailed", {
              defaultValue: "Restore could not be started.",
            }),
          ),
        );
      },
    });
  };

  const enabledLabel = t("settings.serverSettings.backup.enabledLabel", {
    defaultValue: "Automatic backups",
  });
  const intervalLabel = t("settings.serverSettings.backup.intervalLabel", {
    defaultValue: "Backup every",
  });
  const keepLabel = t("settings.serverSettings.backup.keepLastLabel", {
    defaultValue: "Keep last",
  });
  const controlsDisabled = !backup || updateSettings.isPending;

  return (
    <>
      <Section
        label={t("settings.serverSettings.backup.title", { defaultValue: "Database backups" })}
        description={t("settings.serverSettings.backup.description", {
          defaultValue:
            "Automatic snapshots of the metadata database (albums, people, edits) stored in the configured backups folder. Repository media files are not included.",
        })}
      >
        <Group>
          <Row
            name={enabledLabel}
            action={
              <Switch
                aria-label={enabledLabel}
                checked={backup?.enabled ?? true}
                disabled={controlsDisabled}
                onCheckedChange={(enabled) => patchBackup({ enabled })}
              />
            }
          />
          <Row
            name={intervalLabel}
            action={
              <Select
                aria-label={intervalLabel}
                className="w-28"
                value={String(backup?.interval_hours ?? 24)}
                disabled={controlsDisabled}
                onValueChange={(hours) => patchBackup({ interval_hours: Number(hours) })}
                options={intervalPresets.map((hours) => ({
                  value: String(hours),
                  label: t("settings.serverSettings.backup.intervalHours", {
                    defaultValue: "{{hours}} h",
                    hours,
                  }),
                }))}
              />
            }
          />
          <Row
            name={keepLabel}
            action={
              <Input
                size="sm"
                type="number"
                className="w-24"
                aria-label={keepLabel}
                min={1}
                max={365}
                value={backup?.keep_last ?? 14}
                disabled={controlsDisabled}
                onChange={(event) => {
                  const parsed = Number(event.target.value);
                  if (Number.isFinite(parsed) && parsed >= 1) {
                    patchBackup({ keep_last: Math.min(365, Math.trunc(parsed)) });
                  }
                }}
              />
            }
          />
        </Group>
      </Section>

      <Section
        label={t("settings.serverSettings.backup.listTitle", { defaultValue: "Available backups" })}
        description={t("settings.serverSettings.backup.listDescription", {
          defaultValue: "Newest first. A restore replaces the current database.",
        })}
        action={
          <div className="flex items-center gap-1.5">
            <Button variant="ink" size="sm" pending={createBackup.isPending} onClick={onCreate}>
              {t("settings.serverSettings.backup.createNow", { defaultValue: "Back up now" })}
            </Button>
            <Button
              variant="ghost"
              size="sm"
              leadingIcon={<RefreshCw />}
              pending={backupsQuery.isFetching}
              onClick={() => void backupsQuery.refetch()}
            >
              {t("settings.serverSettings.backup.refresh", { defaultValue: "Refresh" })}
            </Button>
          </div>
        }
      >
        {error && !confirming ? <Alert tone="danger">{error}</Alert> : null}
        {restoring ? (
          <Alert
            tone="warning"
            title={t("settings.serverSettings.backup.restoring", {
              defaultValue: "Database restore in progress",
            })}
          >
            {restoreOperation
              ? t(`settings.serverSettings.backup.restorePhases.${restoreOperation.status}`, {
                  defaultValue: t("settings.serverSettings.backup.restoring", {
                    defaultValue: "Database restore in progress",
                  }),
                })
              : t("settings.serverSettings.backup.restoreDisconnect", {
                  defaultValue:
                    "Lumilio Photos may be temporarily unreachable while it restarts. Keep this page open; progress resumes automatically.",
                })}
          </Alert>
        ) : null}
        {createBackup.isSuccess && Date.now() < pollUntil ? (
          <p className="text-body text-fg-muted">
            {t("settings.serverSettings.backup.queued", {
              defaultValue: "Backup queued. It appears below when finished.",
            })}
          </p>
        ) : null}

        {backupsQuery.isLoading ? (
          <div className="flex flex-col gap-2" aria-busy="true">
            <Skeleton className="h-11 w-full" />
            <Skeleton className="h-11 w-full" />
          </div>
        ) : backupsQuery.isError ? (
          <Alert
            tone="danger"
            action={
              <Button size="sm" onClick={() => void backupsQuery.refetch()}>
                {t("common.retry", { defaultValue: "Retry" })}
              </Button>
            }
          >
            {t("settings.serverSettings.backup.listFailed", {
              defaultValue: "Backups could not be loaded.",
            })}
          </Alert>
        ) : backups.length === 0 ? (
          <p className="text-body text-fg-muted">
            {t("settings.serverSettings.backup.empty", { defaultValue: "No backups yet." })}
          </p>
        ) : (
          <Group
            nameLabel={t("settings.serverSettings.backup.nameColumn", {
              defaultValue: "Backup",
            })}
            columns={[
              {
                label: t("settings.serverSettings.backup.createdColumn", {
                  defaultValue: "Created",
                }),
                width: 110,
              },
              {
                label: t("settings.serverSettings.backup.sizeColumn", { defaultValue: "Size" }),
                align: "right",
                width: 72,
              },
              {
                label: t("settings.serverSettings.backup.versionColumn", {
                  defaultValue: "Version",
                }),
                width: 72,
              },
            ]}
          >
            {backups.map((entry) => {
              const name = entry.name ?? "";
              return (
                <Row
                  key={name}
                  mono={name}
                  name={
                    entry.restore_point
                      ? t("settings.serverSettings.backup.restorePointName", {
                          defaultValue: "Restore point",
                        })
                      : t("settings.serverSettings.backup.snapshotName", {
                          defaultValue: "Snapshot",
                        })
                  }
                  cells={[
                    <Timestamp key="created" value={entry.created_at} />,
                    formatBytes(entry.size_bytes ?? 0),
                    entry.app_version ? (
                      <span className="font-mono text-mono">{entry.app_version}</span>
                    ) : null,
                  ]}
                  action={
                    <Button
                      size="sm"
                      disabled={restoring}
                      onClick={() => setConfirming({ name, action: "restore" })}
                    >
                      {t("settings.serverSettings.backup.restore", { defaultValue: "Restore" })}
                    </Button>
                  }
                  menu={
                    <>
                      <MenuItem icon={<Download />} onSelect={() => void onDownload(name)}>
                        {t("settings.serverSettings.backup.download", {
                          defaultValue: "Download",
                        })}
                      </MenuItem>
                      <MenuSeparator />
                      <MenuItem
                        danger
                        disabled={deleteBackup.isPending}
                        onSelect={() => setConfirming({ name, action: "delete" })}
                      >
                        {t("settings.serverSettings.backup.delete", { defaultValue: "Delete" })}
                      </MenuItem>
                    </>
                  }
                />
              );
            })}
          </Group>
        )}
      </Section>

      <ConfirmDialog
        open={confirming !== null}
        onOpenChange={(next) => {
          if (!next) setConfirming(null);
        }}
        tone={confirming?.action === "delete" ? "danger" : "default"}
        title={
          confirming?.action === "delete"
            ? t("settings.serverSettings.backup.confirmDelete", {
                defaultValue: "Delete this backup?",
              })
            : t("settings.serverSettings.backup.confirmRestore", {
                defaultValue: "Replace the current database?",
              })
        }
        description={
          confirming?.action === "delete"
            ? t("settings.serverSettings.backup.confirmDeleteBody", {
                defaultValue: "{{name}} is removed from the backups folder. This cannot be undone.",
                name: confirming?.name,
              })
            : t("settings.serverSettings.backup.confirmRestoreBody", {
                defaultValue:
                  "The database is replaced with {{name}} and the server restarts. A restore point of the current database is kept.",
                name: confirming?.name,
              })
        }
        confirmLabel={
          confirming?.action === "delete"
            ? t("settings.serverSettings.backup.delete", { defaultValue: "Delete" })
            : t("settings.serverSettings.backup.restore", { defaultValue: "Restore" })
        }
        onConfirm={onConfirmedAction}
      />
    </>
  );
}
