// The Recovery inventory (web/'s RecoveryInventoryModal, first slice): what a
// Repository brought along when it was opened or copied here. The Trash it
// keeps until you decide (linked to its Trash view) and the receipts of each
// registration, then the preserved items: each with its class and detail, how
// it is kept and its size, Export (the bytes saved as a file; the item stays)
// and Delete from disk, confirmed, as web/ offers them per item.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Skeleton, TextLink } from "lumilio-ui";
import { DefinitionList, Group, Row } from "../../../components/ledger";
import { ConfirmDialog, Dialog } from "lumilio-ui/overlays";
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
  const load = () =>
    void loadRecovery(props.repositoryId).then(
      (value) => inventory.set(value),
      (failure) => error.set(localizeAPIProblem(failure, t("storagePanel.recovery.loadFailed"))),
    );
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
  const deleteFailure = signal("");
  async function confirmDelete() {
    const item = pendingDelete();
    if (!item?.id) return;
    deleteFailure.set("");
    try {
      await deleteRecoveryItem(props.repositoryId, item.id);
      toast(t("storagePanel.recovery.deleted", { name: recoveryItemFilename(item) }), { tone: "success" });
      load();
    } catch (failure) {
      // web/'s ConfirmDialog keeps the failure inside, the dialog open.
      deleteFailure.set(localizeAPIProblem(failure, t("storagePanel.recovery.actionFailed")));
      throw failure;
    }
  }

  return (
    <Dialog
      open
      size="lg"
      title={t("storagePanel.recovery.title")}
      description={t("storagePanel.recovery.intro", { name: props.name })}
      onClose={props.onClose}
      footer={<Button label={t("common.close")} onPress={props.onClose} />}
    >
      <If
        when={!error()}
        else={
          <Alert tone="danger" action={<Button size="sm" label={t("common.retry")} onPress={load} />}>
            {error()}
          </Alert>
        }
      >
        <If
          when={inventory()}
          else={
            <View accessibilityState={{ busy: true }} class="gap-2">
              <Skeleton width={192} height={16} />
              <Skeleton height={44} />
              <Skeleton height={44} />
            </View>
          }
        >
          <View class="gap-4">
            <DefinitionList
              labelWidth={128}
              items={[
                {
                  label: t("storagePanel.recovery.heldTrash"),
                  value:
                    held() > 0 ? (
                      <TextLink label={tn("storagePanel.recovery.heldTrashValue", held())} class="self-start" onPress={() => props.navigate(`/storage/${props.repositoryId}/trash`)} />
                    ) : (
                      t("storagePanel.recovery.none")
                    ),
                },
                ...receipts().map((receipt, index) => ({
                  label: receipts().length > 1 ? t("storagePanel.recovery.receiptNumbered", { number: index + 1 }) : t("storagePanel.recovery.receipt"),
                  value: formatDateTime((receipt as { recorded_at?: string }).recorded_at, effectiveLanguage()),
                })),
              ]}
            />
            <If when={items().length > 0} else={<Text class="text-sm text-fg-muted">{t("storagePanel.recovery.empty")}</Text>}>
              <Group
                label={t("storagePanel.recovery.title")}
                nameLabel={t("storagePanel.recovery.column.file")}
                columns={[
                  { label: t("storagePanel.recovery.column.kept"), width: 136 },
                  { label: t("storagePanel.recovery.column.size"), align: "right", width: 80 },
                ]}
              >
                <Each of={items()} key={(item) => item.id ?? recoveryItemFilename(item)}>
                  {(item) => {
                    const name = () => recoveryItemFilename(item());
                    const actions = () => (item().actions ?? []) as string[];
                    return (
                      <Row
                        name={name()}
                        description={[recoveryClassLabel(item().class), item().detail].filter(Boolean).join(". ")}
                        cells={[recoveryDispositionLabel(item().disposition), item().size ? formatBytes(item().size!, 1) : null]}
                        action={
                          actions().includes("export") ? (
                            <Button size="sm" leadingIcon="lucide/download" label={t("storagePanel.recovery.export")} pending={exporting() === item().id} onPress={() => void runExport(item())} />
                          ) : null
                        }
                        menuLabel={t("storagePanel.actionsFor", { name: name() })}
                        menu={actions().includes("delete") ? [{ id: "delete", label: t("storagePanel.recovery.deleteItem", { name: name() }), icon: "lucide/trash-2", destructive: true }] : undefined}
                        onMenuSelect={() => {
                          deleteFailure.set("");
                          pendingDelete.set(item());
                        }}
                      />
                    );
                  }}
                </Each>
              </Group>
            </If>
          </View>
        </If>
      </If>
      <ConfirmDialog
        open={pendingDelete() !== null}
        destructive
        title={t("storagePanel.recovery.deleteTitle", { name: pendingDelete() ? recoveryItemFilename(pendingDelete()!) : "" })}
        description={t("storagePanel.recovery.deleteWarning")}
        confirmLabel={t("storagePanel.recovery.confirmDelete", { name: pendingDelete() ? recoveryItemFilename(pendingDelete()!) : "" })}
        cancelLabel={t("common.cancel")}
        error={deleteFailure() || undefined}
        onConfirm={confirmDelete}
        onClose={() => {
          deleteFailure.set("");
          pendingDelete.set(null);
        }}
      />
    </Dialog>
  );
}
