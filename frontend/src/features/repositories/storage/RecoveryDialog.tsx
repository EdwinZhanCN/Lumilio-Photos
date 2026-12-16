// The Recovery inventory (web/'s RecoveryInventoryModal, first slice): what a
// Repository brought along when it was opened or copied here. The Trash it
// keeps until you decide (linked to its Trash view) and the receipts of each
// registration, then the preserved items: each with its class and detail, how
// it is kept and its size, Export (the bytes saved as a file; the item stays)
// and Delete from disk, confirmed, as web/ offers them per item.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Icon, IconButton, Spinner } from "lumilio-ui";
import { ConfirmDialog, Dialog, Menu } from "lumilio-ui/overlays";
import { formatBytes } from "../../../lib/format";
import { toast } from "../../../lib/toast";
import { recoveryClassLabel, recoveryDispositionLabel } from "./recoveryCopy";
import { tn } from "../../../lib/i18n";
import { effectiveLanguage } from "../../../lib/preferences";
import { localizeAPIProblem } from "../../../lib/problem";
import { deleteRecoveryItem, exportRecoveryItem, loadRecovery, recoveryItemFilename, type RecoveryItem, type RepositoryRecovery } from "./api";
import { formatDateTime } from "./time";

export function RecoveryDialog(props: { repositoryId: string; name: string; navigate: (path: string) => void; onClose: () => void }) {
  const inventory = signal<RepositoryRecovery | null>(null);
  const error = signal("");
  const load = () => void loadRecovery(props.repositoryId).then((value) => inventory.set(value), (failure) => error.set(localizeAPIProblem(failure, t("storagePanel.recovery.loadFailed"))));
  load();
  const held = () => inventory()?.trash?.held_count ?? 0;
  const receipts = () => inventory()?.receipts ?? [];
  const items = () => (inventory()?.items ?? []) as RecoveryItem[];
  const exporting = signal<string | null>(null);
  const pendingDelete = signal<RecoveryItem | null>(null);
  async function runExport(item: RecoveryItem) {
    exporting.set(item.id ?? null);
    try {
      await exportRecoveryItem(props.repositoryId, item);
    } catch (failure) {
      toast(localizeAPIProblem(failure, t("storagePanel.recovery.actionFailed")), { tone: "danger" });
    } finally {
      exporting.set(null);
    }
  }
  async function confirmDelete() {
    const item = pendingDelete();
    if (!item?.id) return;
    try {
      await deleteRecoveryItem(props.repositoryId, item.id);
      toast(t("storagePanel.recovery.deleted", { name: recoveryItemFilename(item) }), { tone: "success" });
      load();
    } catch (failure) {
      toast(localizeAPIProblem(failure, t("storagePanel.recovery.actionFailed")), { tone: "danger" });
    }
  }
  return (
    <Dialog open title={t("storagePanel.recovery.title")} description={t("storagePanel.recovery.intro", { name: props.name })} onClose={props.onClose} footer={<Button variant="ghost" label={t("common.close")} onPress={props.onClose} />}>
      {error() ? (
        <Alert tone="danger" action={<Button size="sm" label={t("common.retry")} onPress={load} />}>{error()}</Alert>
      ) : !inventory() ? (
        <Spinner label={t("common.loading")} />
      ) : (
        <View class="gap-2">
          <View class="flex-row gap-3">
            <Text class="w-32 text-sm text-fg-muted">{t("storagePanel.recovery.heldTrash")}</Text>
            {held() > 0 ? (
              <View role="link" accessibilityLabel={tn("storagePanel.recovery.heldTrashValue", held())} onPress={() => props.navigate(`/storage/${props.repositoryId}/trash`)}>
                <Text class="text-sm text-accent-text">{tn("storagePanel.recovery.heldTrashValue", held())}</Text>
              </View>
            ) : (
              <Text class="text-sm text-fg">{t("storagePanel.recovery.none")}</Text>
            )}
          </View>
          {receipts().map((receipt, index) => (
            <View class="flex-row gap-3">
              <Text class="w-32 text-sm text-fg-muted">
                {receipts().length > 1 ? t("storagePanel.recovery.receiptNumbered", { number: index + 1 }) : t("storagePanel.recovery.receipt")}
              </Text>
              <Text class="text-sm text-fg">{formatDateTime((receipt as { recorded_at?: string }).recorded_at, effectiveLanguage())}</Text>
            </View>
          ))}
          {items().length === 0 ? (
            <Text class="text-sm text-fg-muted">{t("storagePanel.recovery.empty")}</Text>
          ) : (
            <View role="table" accessibilityLabel={t("storagePanel.recovery.title")} class="overflow-hidden rounded-lg border border-border">
              <View role="row" class="flex-row items-center gap-3 bg-bg-sunken px-3 py-2">
                <View role="columnheader" class="min-w-0 flex-1"><Text class="text-xs text-fg-subtle">{t("storagePanel.recovery.column.file")}</Text></View>
                <View role="columnheader" class="w-28"><Text class="text-xs text-fg-subtle">{t("storagePanel.recovery.column.kept")}</Text></View>
                <View role="columnheader" class="w-16 items-end"><Text class="text-xs text-fg-subtle">{t("storagePanel.recovery.column.size")}</Text></View>
                <View role="columnheader" class="w-28" />
              </View>
              {items().map((item) => {
                const name = recoveryItemFilename(item);
                const actions = (item.actions ?? []) as string[];
                return (
                  <View role="row" class="flex-row items-center gap-3 border-t border-border px-3 py-2">
                    <View role="cell" class="min-w-0 flex-1">
                      <Text class="text-sm font-medium text-fg">{name}</Text>
                      <Text class="text-xs text-fg-muted">{[recoveryClassLabel(item.class), item.detail].filter(Boolean).join(". ")}</Text>
                    </View>
                    <View role="cell" class="w-28"><Text class="text-xs text-fg">{recoveryDispositionLabel(item.disposition)}</Text></View>
                    <View role="cell" class="w-16 items-end"><Text class="text-xs text-fg">{item.size ? formatBytes(item.size, 1) : "—"}</Text></View>
                    <View role="cell" class="w-28 flex-row items-center justify-end gap-1">
                      {actions.includes("export") ? (
                        <Button size="sm" leadingIcon="lucide/download" label={t("storagePanel.recovery.export")} disabled={exporting() === item.id} onPress={() => void runExport(item)} />
                      ) : null}
                      {actions.includes("delete") ? (
                        <Menu
                          trigger={<IconButton size="sm" label={t("storagePanel.actionsFor", { name })} icon={<Icon name="lucide/ellipsis" />} onPress={() => undefined} />}
                          items={[{ id: "delete", label: t("storagePanel.recovery.deleteItem", { name }), destructive: true }]}
                          onSelect={() => pendingDelete.set(item)}
                        />
                      ) : null}
                    </View>
                  </View>
                );
              })}
            </View>
          )}
        </View>
      )}
      <ConfirmDialog
        open={pendingDelete() !== null}
        destructive
        title={t("storagePanel.recovery.deleteTitle", { name: pendingDelete() ? recoveryItemFilename(pendingDelete()!) : "" })}
        description={t("storagePanel.recovery.deleteWarning")}
        confirmLabel={t("storagePanel.recovery.confirmDelete", { name: pendingDelete() ? recoveryItemFilename(pendingDelete()!) : "" })}
        cancelLabel={t("common.cancel")}
        onConfirm={() => void confirmDelete()}
        onClose={() => pendingDelete.set(null)}
      />
    </Dialog>
  );
}
