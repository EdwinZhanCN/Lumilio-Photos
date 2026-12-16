// web/'s RemoveRepositoryModal and RenameRepositoryModal. Remove shows what it
// touches (the Server's removal impact) and needs the name typed; the files
// stay on disk. Rename changes the display name only.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Field } from "lumilio-ui";
import { Dialog } from "lumilio-ui/overlays";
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
  void removalImpact(props.row.id).then((value) => impact.set(value), () => impactFailed.set(true));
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
    } finally {
      pending.set(false);
    }
  }
  const fact = (label: string, value: string) => (
    <View class="flex-row gap-3">
      <Text class="w-44 text-sm text-fg-muted">{label}</Text>
      <Text class="text-sm text-fg">{value}</Text>
    </View>
  );
  return (
    <Dialog
      open
      role="alertdialog"
      title={t("manage.repositories.removeTitle", { name: props.row.name })}
      onClose={props.onClose}
      footer={
        <Button
          variant="danger"
          label={t("manage.repositories.removeAction", { name: props.row.name })}
          disabled={!confirmed() || pending() || !impact()}
          onPress={() => void remove()}
        />
      }
    >
      <View class="gap-4">
        {impactFailed() ? (
          <Alert tone="danger">{t("manage.repositories.removeImpactFailed")}</Alert>
        ) : impact() ? (
          <View class="gap-1">
            {fact(t("manage.repositories.removeAssetCount"), String(impact()!.asset_count))}
            {fact(t("manage.repositories.removeAlbumCount"), String(impact()!.album_count))}
            {fact(t("manage.repositories.removeTaskCount"), String(impact()!.active_task_count))}
            {fact(t("manage.repositories.removeCloudImportCount"), String(impact()!.cloud_import_count))}
            {fact(t("manage.repositories.removeCatalogBytes"), formatBytes(impact()!.catalog_media_bytes ?? 0))}
          </View>
        ) : null}
        {failure() ? <Alert tone="danger">{failure()}</Alert> : null}
        <Field label={t("manage.repositories.removeConfirmationLabel", { name: props.row.name })} value={typed()} onChange={(value) => typed.set(value)} />
      </View>
    </Dialog>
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
