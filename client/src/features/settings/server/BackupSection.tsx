// Settings → Server: database backups (web/'s BackupSection), as two Ledger
// Sections. The automatic schedule (on, every N hours, keep the last N) in a
// Group, then the list as a tabular Group whose rows stack where the name
// column would be narrower than 160 px (Back up now, Refresh; per backup
// Restore, and Download and Delete in its menu). Restore is
// confirmed, then followed as a durable operation across the Server's restart;
// a completed restore reloads the page, whose every cached fact changed (the
// desktop app starts anew).
import { effect, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Field, Skeleton } from "lumilio-ui";
import { Select, Switch } from "lumilio-ui/controls";
import { ConfirmDialog } from "lumilio-ui/overlays";
import { Section } from "../../../components/page";
import { Group, Row, Timestamp } from "../../../components/ledger";
import { formatBytes } from "../../../lib/format";
import { localizeAPIProblem, localizeProblemReference } from "../../../lib/problem";
import { desktop, restartApp } from "../../../platform/desktop";
import { reloadPage } from "../../../platform/download";
import {
  createBackup,
  deleteBackup,
  downloadBackup,
  latestRestore,
  listBackups,
  loadBackupSettings,
  patchBackupSettings,
  readRestore,
  readRestoreId,
  restoreBackup,
  saveRestoreId,
  TERMINAL_RESTORE,
  type BackupEntry,
  type BackupSettings,
  type RestoreOperation,
} from "./backups";

const INTERVAL_PRESETS = [6, 12, 24, 48, 168];

export function BackupSection() {
  const settings = signal<BackupSettings | null>(null);
  const backups = signal<BackupEntry[] | null>(null);
  const listFailed = signal(false);
  const refreshing = signal(false);
  const creating = signal(false);
  const patching = signal(false);
  const deleting = signal(false);
  const queued = signal(false);
  const error = signal("");
  const confirming = signal<{ name: string; action: "delete" | "restore" } | null>(null);
  const restoreId = signal<string | null>(null);
  const restore = signal<RestoreOperation | null>(null);

  async function refresh() {
    refreshing.set(true);
    try {
      backups.set(await listBackups());
      listFailed.set(false);
    } catch {
      listFailed.set(true);
    } finally {
      refreshing.set(false);
    }
  }
  // After this body: refresh marks itself pending, and a body writes no signal.
  void Promise.resolve().then(refresh);
  void loadBackupSettings().then(
    (value) => settings.set(value),
    () => null,
  );

  // A restore in flight survives a reload: from the saved receipt, else the latest.
  void readRestoreId().then(async (saved) => {
    const latest = saved ? null : await latestRestore();
    const id = saved ?? (latest && !TERMINAL_RESTORE.has(latest.status) ? latest.id : null);
    if (id) restoreId.set(id);
  });
  // Follow the receipt across the restart; completed starts the client over.
  effect(() => {
    const id = restoreId();
    if (!id) return;
    let stopped = false;
    const poll = async () => {
      while (!stopped) {
        const operation = await readRestore(id);
        if (stopped) return;
        if (operation) {
          restore.set(operation);
          if (operation.status === "completed") {
            await saveRestoreId(null);
            setTimeout(desktop ? () => void restartApp() : reloadPage, 750);
            return;
          }
          if (operation.status === "rolled_back" || operation.status === "failed") {
            await saveRestoreId(null);
            restoreId.set(null);
            error.set(localizeProblemReference(operation.problem, t("settings.serverSettings.backup.restoreFailed")));
            return;
          }
        }
        await new Promise((resolve) => setTimeout(resolve, 1500));
      }
    };
    void poll();
    return () => {
      stopped = true;
    };
  });

  // web/ drops a failed schedule change or Back up now without a word; here
  // either says so, with the Server's Problem when it gave one.
  async function patch(next: BackupSettings) {
    error.set("");
    patching.set(true);
    try {
      settings.set(await patchBackupSettings(next));
    } catch (failure) {
      error.set(localizeAPIProblem(failure, t("settings.section.saveFailed")));
    } finally {
      patching.set(false);
    }
  }
  async function backUpNow() {
    if (creating()) return;
    error.set("");
    creating.set(true);
    try {
      await createBackup();
      creating.set(false);
      queued.set(true);
      // The dump appears when the background job finishes: look for it a while.
      for (let i = 0; i < 10; i++) {
        await new Promise((resolve) => setTimeout(resolve, 3000));
        await refresh();
      }
      queued.set(false);
    } catch (failure) {
      creating.set(false);
      error.set(localizeAPIProblem(failure, t("settings.section.saveFailed")));
    }
  }
  async function confirmed() {
    const target = confirming();
    if (!target) return;
    confirming.set(null);
    error.set("");
    if (target.action === "delete") {
      deleting.set(true);
      try {
        await deleteBackup(target.name);
        await refresh();
      } catch {
        error.set(t("settings.serverSettings.backup.deleteFailed"));
      } finally {
        deleting.set(false);
      }
      return;
    }
    try {
      const operation = await restoreBackup(target.name);
      await saveRestoreId(operation.id);
      restore.set(operation);
      restoreId.set(operation.id);
    } catch (failure) {
      error.set(localizeAPIProblem(failure, t("settings.serverSettings.backup.restoreFailed")));
    }
  }
  const restoring = () => restoreId() !== null;
  const disabled = () => settings() === null || patching();

  const enabledLabel = () => t("settings.serverSettings.backup.enabledLabel");
  const intervalLabel = () => t("settings.serverSettings.backup.intervalLabel");
  const keepLabel = () => t("settings.serverSettings.backup.keepLastLabel");
  return (
    <>
      <Section label={t("settings.serverSettings.backup.title")} description={t("settings.serverSettings.backup.description")}>
        <Group>
          <Row name={enabledLabel()} action={<Switch hideLabel label={enabledLabel()} checked={settings()?.enabled ?? true} disabled={disabled()} onChange={(enabled) => void patch({ enabled })} />} />
          <Row
            name={intervalLabel()}
            action={
              <View class="w-28">
                <Select
                  label={intervalLabel()}
                  disabled={disabled()}
                  value={String(settings()?.interval_hours ?? 24)}
                  options={INTERVAL_PRESETS.map((hours) => ({ value: String(hours), title: t("settings.serverSettings.backup.intervalHours", { hours }) }))}
                  onChange={(value) => void patch({ interval_hours: Number(value) })}
                />
              </View>
            }
          />
          <Row
            name={keepLabel()}
            action={
              <View class="w-24">
                <Field
                  size="sm"
                  hideLabel
                  label={keepLabel()}
                  inputMode="numeric"
                  disabled={disabled()}
                  value={String(settings()?.keep_last ?? 14)}
                  onChange={(value) => {
                    const parsed = Number(value);
                    if (Number.isFinite(parsed) && parsed >= 1) void patch({ keep_last: Math.min(365, Math.trunc(parsed)) });
                  }}
                />
              </View>
            }
          />
        </Group>
      </Section>
      <Section
        label={t("settings.serverSettings.backup.listTitle")}
        description={t("settings.serverSettings.backup.listDescription")}
        action={
          <View class="flex-row items-center gap-1.5">
            <Button variant="primary" size="sm" label={t("settings.serverSettings.backup.createNow")} pending={creating()} onPress={() => void backUpNow()} />
            <Button variant="ghost" size="sm" leadingIcon="lucide/refresh-cw" label={t("settings.serverSettings.backup.refresh")} pending={refreshing()} onPress={() => void refresh()} />
          </View>
        }
      >
        <View class="gap-3">
          <If when={error() && !confirming()}>
            <Alert tone="danger">{error()}</Alert>
          </If>
          <If when={restoring()}>
            <Alert tone="warning" title={t("settings.serverSettings.backup.restoring")}>
              {restore() ? t("settings.serverSettings.backup.restoring") : t("settings.serverSettings.backup.restoreDisconnect")}
            </Alert>
          </If>
          <If when={queued()}>
            <Text class="text-sm text-fg-muted">{t("settings.serverSettings.backup.queued")}</Text>
          </If>
          <If
            when={!listFailed()}
            else={
              <Alert tone="danger" action={<Button size="sm" label={t("common.retry")} onPress={() => void refresh()} />}>
                {t("settings.serverSettings.backup.listFailed")}
              </Alert>
            }
          >
            <If
              when={backups()}
              else={
                <View accessibilityState={{ busy: true }} class="gap-2">
                  <Skeleton height={44} />
                  <Skeleton height={44} />
                </View>
              }
            >
              {(list) => (
                <If when={list().length > 0} else={<Text class="text-sm text-fg-muted">{t("settings.serverSettings.backup.empty")}</Text>}>
                  <Group
                    label={t("settings.serverSettings.backup.listTitle")}
                    nameLabel={t("settings.serverSettings.backup.nameColumn")}
                    nameMinWidth={160}
                    columns={[
                      { label: t("settings.serverSettings.backup.createdColumn"), width: 110 },
                      { label: t("settings.serverSettings.backup.sizeColumn"), align: "right", width: 72 },
                      { label: t("settings.serverSettings.backup.versionColumn"), width: 72 },
                    ]}
                  >
                    <Each of={list()} key={(entry) => entry.name}>
                      {(entry) => (
                        <Row
                          name={entry().restore_point ? t("settings.serverSettings.backup.restorePointName") : t("settings.serverSettings.backup.snapshotName")}
                          mono={entry().name}
                          cells={[
                            <Timestamp value={entry().created_at} />,
                            formatBytes(entry().size_bytes ?? 0),
                            entry().app_version ? <Text class="font-mono text-xs text-fg-muted">{entry().app_version!}</Text> : null,
                          ]}
                          action={
                            <Button size="sm" label={t("settings.serverSettings.backup.restore")} disabled={restoring()} onPress={() => confirming.set({ name: entry().name, action: "restore" })} />
                          }
                          menu={[
                            { id: "download", label: t("settings.serverSettings.backup.download"), icon: "lucide/download" },
                            { id: "delete", label: t("settings.serverSettings.backup.delete"), destructive: true, separatorBefore: true, disabled: deleting() },
                          ]}
                          onMenuSelect={(id) => {
                            if (id === "download") void downloadBackup(entry().name).catch(() => error.set(t("settings.serverSettings.backup.downloadFailed")));
                            else confirming.set({ name: entry().name, action: "delete" });
                          }}
                        />
                      )}
                    </Each>
                  </Group>
                </If>
              )}
            </If>
          </If>
        </View>
      </Section>
      <ConfirmDialog
        open={confirming() !== null}
        destructive={confirming()?.action === "delete"}
        title={confirming()?.action === "delete" ? t("settings.serverSettings.backup.confirmDelete") : t("settings.serverSettings.backup.confirmRestore")}
        description={
          confirming()?.action === "delete"
            ? t("settings.serverSettings.backup.confirmDeleteBody", { name: confirming()?.name ?? "" })
            : t("settings.serverSettings.backup.confirmRestoreBody", { name: confirming()?.name ?? "" })
        }
        confirmLabel={confirming()?.action === "delete" ? t("settings.serverSettings.backup.delete") : t("settings.serverSettings.backup.restore")}
        cancelLabel={t("common.cancel")}
        onConfirm={() => void confirmed()}
        onClose={() => confirming.set(null)}
      />
    </>
  );
}
