// web/'s RemoveRepositoryModal and RenameRepositoryModal. Remove shows what it
// touches (the Server's removal impact) and needs the name typed; the files
// stay on disk. Rename changes the display name only.
import { signal, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Field, Skeleton } from "lumilio-ui";
import { ConfirmDialog, Dialog } from "lumilio-ui/overlays";
import { DefinitionList } from "../../../components/ledger";
import { formatBytes } from "../../../lib/format";
import { localizeAPIProblem } from "../../../lib/problem";
import { toast } from "../../../lib/toast";
import { repositoryNameErrorMessage, validateRepositoryName } from "../model";
import { removalImpact, removeRepository, renameRepository, type RemovalImpact } from "./api";
import type { RepositoryRow } from "./viewModel";

export function RemoveRepositoryDialog(props: { row: RepositoryRow; onClose: () => void; onDone: () => void }) {
  const typed = signal("");
  const impact = signal<RemovalImpact | null>(null);
  const impactFailed = signal(false);
  const pending = signal(false);
  const failure = signal("");
  void removalImpact(props.row.id).then(
    (value) => impact.set(value),
    () => impactFailed.set(true),
  );
  const confirmed = () => typed() === props.row.name;
  async function remove() {
    if (!confirmed() || pending() || !impact()) return;
    pending.set(true);
    failure.set("");
    try {
      await removeRepository(props.row.id, typed());
      toast(t("manage.repositories.removeSuccess", { name: props.row.name }), { tone: "success" });
      props.onDone();
    } catch (error) {
      failure.set(localizeAPIProblem(error, t("manage.repositories.removeFailed")));
      throw error;
    } finally {
      pending.set(false);
    }
  }
  const count = (value: number | undefined) => (value ?? 0).toLocaleString();
  // web/'s RemoveRepositoryModal: the safety sentence as the description, the
  // removal impact as a definition list, the name typed to confirm.
  return (
    <ConfirmDialog
      open
      destructive
      size="md"
      title={t("manage.repositories.removeTitle", { name: props.row.name })}
      description={t("manage.repositories.removeSafetyWarning")}
      confirmLabel={t("manage.repositories.removeAction", { name: props.row.name })}
      cancelLabel={t("common.cancel")}
      confirmDisabled={!confirmed() || !impact()}
      pending={pending()}
      error={failure() || undefined}
      onConfirm={remove}
      onClose={props.onClose}
    >
      <View class="gap-4">
        <If when={!impactFailed()} else={<Alert tone="danger">{t("manage.repositories.removeImpactFailed")}</Alert>}>
          <If
            when={impact()}
            else={
              <View accessibilityState={{ busy: true }} class="gap-2">
                <Skeleton width={192} height={16} />
                <Skeleton width={160} height={16} />
                <Skeleton width={176} height={16} />
              </View>
            }
          >
            <DefinitionList
              labelWidth={176}
              items={[
                { label: t("manage.repositories.removeAssetCount"), value: count(impact()?.asset_count) },
                { label: t("manage.repositories.removeAlbumCount"), value: count(impact()?.album_count) },
                { label: t("manage.repositories.removeTaskCount"), value: count(impact()?.active_task_count) },
                { label: t("manage.repositories.removeCloudImportCount"), value: count(impact()?.cloud_import_count) },
                { label: t("manage.repositories.removeCatalogBytes"), value: formatBytes(impact()?.catalog_media_bytes ?? 0) },
              ]}
            />
          </If>
        </If>
        <Field label={t("manage.repositories.removeConfirmationLabel", { name: props.row.name })} autoComplete="off" disabled={pending()} value={typed()} onChange={(value) => typed.set(value)} />
      </View>
    </ConfirmDialog>
  );
}

export function RenameRepositoryDialog(props: { row: RepositoryRow; onClose: () => void; onDone: () => void }) {
  const name = signal(props.row.name);
  const pending = signal(false);
  const failure = signal("");
  const error = () => validateRepositoryName(name());
  async function save() {
    if (error() || pending() || name() === props.row.name) return;
    pending.set(true);
    failure.set("");
    try {
      await renameRepository(props.row.id, name());
      toast(t("manage.repositories.renameSuccess", { name: name() }), { tone: "success" });
      props.onDone();
    } catch (failed) {
      failure.set(localizeAPIProblem(failed, t("manage.repositories.renameFailed")));
    } finally {
      pending.set(false);
    }
  }
  return (
    <Dialog
      open
      title={t("manage.repositories.renameTitle")}
      onClose={props.onClose}
      footer={<Button variant="primary" label={t("manage.repositories.renameSubmit")} disabled={Boolean(error()) || pending() || name() === props.row.name} onPress={() => void save()} />}
    >
      <View class="gap-3">
        {failure() ? <Alert tone="danger">{failure()}</Alert> : null}
        <Field
          label={t("manage.repositories.renameLabel")}
          value={name()}
          error={name().length > 0 && error() ? repositoryNameErrorMessage(error()!) : undefined}
          onChange={(value) => name.set(value)}
          onSubmit={() => void save()}
        />
      </View>
    </Dialog>
  );
}
