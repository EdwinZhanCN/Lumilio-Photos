// Settings → Server: database backups (web/'s BackupSection). The automatic
// schedule (on, every N hours, keep the last N), then the list (Back up now,
// Refresh; per backup Restore, and Download and Delete in its menu). Restore is
// confirmed, then followed as a durable operation across the Server's restart;
// a completed restore reloads the page, whose every cached fact changed.
import { effect, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Field, Heading, Icon, IconButton, Spinner } from "lumilio-ui";
import { Select, Switch } from "lumilio-ui/controls";
import { ConfirmDialog, Menu } from "lumilio-ui/overlays";
import { formatBytes } from "../../../lib/format";
import { effectiveLanguage } from "../../../lib/preferences";
import { localizeAPIProblem, localizeProblemReference } from "../../../lib/problem";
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

const created = (value: string) => {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : new Intl.DateTimeFormat(effectiveLanguage(), { dateStyle: "medium", timeStyle: "short" }).format(date);
};

export function BackupSection() {
  const settings = signal<BackupSettings | null>(null);
  const backups = signal<BackupEntry[] | null>(null);
  const listFailed = signal(false);
  const refreshing = signal(false);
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
  void refresh();
  void loadBackupSettings().then((value) => settings.set(value), () => null);

  // A restore in flight survives a reload: from the saved receipt, else the latest.
  void readRestoreId().then(async (saved) => {
    const latest = saved ? null : await latestRestore();
    const id = saved ?? (latest && !TERMINAL_RESTORE.has(latest.status) ? latest.id : null);
    if (id) restoreId.set(id);
  });
  // Follow the receipt across the restart; completed reloads the page.
  effect(() => {
    const id = restoreId();
    if (!id) return;
    let stopped = false;
    const poll = async () => {
      while (!stopped) {
        const operation = await readRestore(id);
        if (operation) {
          restore.set(operation);
          if (operation.status === "completed") {
            await saveRestoreId(null);
            setTimeout(reloadPage, 750);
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

  async function patch(next: BackupSettings) {
    error.set("");
    try {
      settings.set(await patchBackupSettings(next));
    } catch (failure) {
      error.set(localizeAPIProblem(failure, t("settings.serverSettings.backup.listFailed")));
    }
  }
  async function backUpNow() {
    error.set("");
    try {
      await createBackup();
      queued.set(true);
      // The dump appears when the background job finishes: look for it a while.
      for (let i = 0; i < 10; i++) {
        await new Promise((resolve) => setTimeout(resolve, 3000));
        await refresh();
      }
      queued.set(false);
    } catch (failure) {
      error.set(localizeAPIProblem(failure, t("settings.serverSettings.backup.listFailed")));
    }
  }
  async function confirmed() {
    const target = confirming();
    if (!target) return;
    confirming.set(null);
    error.set("");
    if (target.action === "delete") {
      try {
        await deleteBackup(target.name);
        await refresh();
      } catch {
        error.set(t("settings.serverSettings.backup.deleteFailed"));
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
  const disabled = () => settings() === null;

  return (
    <View class="gap-6">
      <View class="gap-3">
        <View class="gap-1">
          <Heading level={2}>{t("settings.serverSettings.backup.title")}</Heading>
          <Text class="text-sm text-fg-muted">{t("settings.serverSettings.backup.description")}</Text>
        </View>
        <View class="gap-3 rounded-lg border border-border p-3">
          <Switch label={t("settings.serverSettings.backup.enabledLabel")} checked={settings()?.enabled ?? true} onChange={(enabled) => !disabled() && void patch({ enabled })} />
          <Select
            label={t("settings.serverSettings.backup.intervalLabel")}
            disabled={disabled()}
            value={String(settings()?.interval_hours ?? 24)}
            options={INTERVAL_PRESETS.map((hours) => ({ value: String(hours), title: t("settings.serverSettings.backup.intervalHours", { hours }) }))}
            onChange={(value) => void patch({ interval_hours: Number(value) })}
          />
          <Field
            label={t("settings.serverSettings.backup.keepLastLabel")}
            inputMode="numeric"
            disabled={disabled()}
            value={String(settings()?.keep_last ?? 14)}
            onChange={(value) => {
              const parsed = Number(value);
              if (Number.isFinite(parsed) && parsed >= 1) void patch({ keep_last: Math.min(365, Math.trunc(parsed)) });
            }}
          />
        </View>
      </View>
      <View class="gap-3">
        <View class="flex-row items-center gap-2">
          <View class="flex-1 gap-1">
            <Heading level={2}>{t("settings.serverSettings.backup.listTitle")}</Heading>
            <Text class="text-sm text-fg-muted">{t("settings.serverSettings.backup.listDescription")}</Text>
          </View>
          <Button variant="primary" size="sm" label={t("settings.serverSettings.backup.createNow")} onPress={() => void backUpNow()} />
          <Button variant="ghost" size="sm" leadingIcon="lucide/refresh-cw" label={t("settings.serverSettings.backup.refresh")} disabled={refreshing()} onPress={() => void refresh()} />
        </View>
        {error() && !confirming() ? <Alert tone="danger">{error()}</Alert> : null}
        {restoring() ? (
          <Alert tone="warning" title={t("settings.serverSettings.backup.restoring")}>
            {restore() ? t("settings.serverSettings.backup.restoring") : t("settings.serverSettings.backup.restoreDisconnect")}
          </Alert>
        ) : null}
        {queued() ? <Text class="text-sm text-fg-muted">{t("settings.serverSettings.backup.queued")}</Text> : null}
        {backups() === null && !listFailed() ? (
          <Spinner label={t("common.loading")} />
        ) : listFailed() ? (
          <Alert tone="danger" action={<Button size="sm" label={t("common.retry")} onPress={() => void refresh()} />}>
            {t("settings.serverSettings.backup.listFailed")}
          </Alert>
        ) : backups()!.length === 0 ? (
          <Text class="text-sm text-fg-muted">{t("settings.serverSettings.backup.empty")}</Text>
        ) : (
          <View role="table" accessibilityLabel={t("settings.serverSettings.backup.listTitle")} class="overflow-hidden rounded-lg border border-border">
            <View role="row" class="flex-row items-center gap-4 bg-bg-sunken px-3.5 py-2">
              <View role="columnheader" class="min-w-0 flex-1"><Text class="text-xs text-fg-subtle">{t("settings.serverSettings.backup.nameColumn")}</Text></View>
              <View role="columnheader" class="w-36"><Text class="text-xs text-fg-subtle">{t("settings.serverSettings.backup.createdColumn")}</Text></View>
              <View role="columnheader" class="w-20 items-end"><Text class="text-xs text-fg-subtle">{t("settings.serverSettings.backup.sizeColumn")}</Text></View>
              <View role="columnheader" class="w-24"><Text class="text-xs text-fg-subtle">{t("settings.serverSettings.backup.versionColumn")}</Text></View>
              <View role="columnheader" class="w-36" />
            </View>
            {backups()!.map((entry) => (
              <View role="row" class="flex-row items-center gap-4 border-t border-border px-3.5 py-2.5">
                <View role="cell" class="min-w-0 flex-1 gap-0.5">
                  <Text class="text-sm font-medium text-fg">
                    {entry.restore_point ? t("settings.serverSettings.backup.restorePointName") : t("settings.serverSettings.backup.snapshotName")}
                  </Text>
                  <View selectable>
                    <Text class="font-mono text-xs text-fg-muted">{entry.name}</Text>
                  </View>
                </View>
                <View role="cell" class="w-36"><Text class="text-sm text-fg">{created(entry.created_at)}</Text></View>
                <View role="cell" class="w-20 items-end"><Text class="text-sm text-fg">{formatBytes(entry.size_bytes ?? 0)}</Text></View>
                <View role="cell" class="w-24"><Text class="font-mono text-xs text-fg">{entry.app_version ?? ""}</Text></View>
                <View role="cell" class="w-36 flex-row items-center justify-end gap-1">
                  <Button size="sm" label={t("settings.serverSettings.backup.restore")} disabled={restoring()} onPress={() => confirming.set({ name: entry.name, action: "restore" })} />
                  <Menu
                    trigger={<IconButton size="sm" label={t("common.moreActions")} icon={<Icon name="lucide/ellipsis" />} onPress={() => undefined} />}
                    items={[
                      { id: "download", label: t("settings.serverSettings.backup.download") },
                      { id: "delete", label: t("settings.serverSettings.backup.delete"), destructive: true, separatorBefore: true },
                    ]}
                    onSelect={(id) => {
                      if (id === "download") void downloadBackup(entry.name).catch(() => error.set(t("settings.serverSettings.backup.downloadFailed")));
                      else confirming.set({ name: entry.name, action: "delete" });
                    }}
                  />
                </View>
              </View>
            ))}
          </View>
        )}
      </View>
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
    </View>
  );
}
