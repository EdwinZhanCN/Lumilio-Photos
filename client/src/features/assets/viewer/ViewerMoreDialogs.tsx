// The viewer's More actions (web/'s AssetViewerActions): Add to album (one
// album picked from the list), Retry Processing (web/'s RetryProcessingDialog:
// the stages this asset's type supports, by category, or a forced full
// retry), and Move to Trash with web/'s AssetDeleteImpact (the catalog's
// preview; the delete rechecks every file). Share and View original need no
// dialog of theirs.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, LabelText, Spinner } from "lumilio-ui";
import { Checkbox } from "lumilio-ui/controls";
import { ConfirmDialog, Dialog } from "lumilio-ui/overlays";
import { DefinitionList, Group, Row, SpecStrip } from "../../../components/ledger";
import { formatBytes } from "../../../lib/format";
import { tn } from "../../../lib/i18n";
import { localizeAPIProblem } from "../../../lib/problem";
import { api } from "../../../lib/session";
import { toast } from "../../../lib/toast";
import { addToAlbum, loadAlbums, type AlbumOption } from "../actions";
import { deleteAsset } from "./assetEdits";

type DeleteImpact = { assets?: number; files?: number; bytes?: number; repositories?: { name?: string }[] | null; retention_days?: number };

/**
 * Move to Trash, confirmed over web/'s deletion preview: Confirm waits for the
 * preview, and a failure stays in the dialog (web/'s AssetViewer test).
 */
export function TrashDialog(props: { assetId: string; filename: string; onClose: () => void; onTrashed: () => void }) {
  const impact = signal<DeleteImpact | "error" | null>(null);
  const failure = signal("");
  const load = () => {
    impact.set(null);
    void api.POST("/api/v1/assets/delete-impact" as never, { body: { asset_ids: [props.assetId] } } as never).then(
      ({ data, error }: { data?: unknown; error?: unknown }) => impact.set(error || !data ? "error" : (data as DeleteImpact)),
      () => impact.set("error"),
    );
  };
  load();
  async function confirm() {
    failure.set("");
    try {
      await deleteAsset(props.assetId);
      props.onTrashed();
    } catch (error) {
      failure.set(localizeAPIProblem(error, t("delete.error")));
      throw error;
    }
  }
  const ready = () => impact() !== null && impact() !== "error";
  const known = () => impact() as DeleteImpact;
  return (
    <ConfirmDialog
      open
      destructive
      title={t("delete.confirmTitle")}
      description={t("delete.confirmMessage", { filename: props.filename })}
      confirmLabel={t("delete.confirm")}
      cancelLabel={t("common.cancel")}
      confirmDisabled={!ready()}
      error={failure() || undefined}
      onConfirm={confirm}
      onClose={props.onClose}
    >
      {/* web/'s AssetDeleteImpact: what moves to the Trash, and for how long. */}
      <If
        when={impact() !== "error"}
        else={
          <Alert tone="danger" action={<Button size="sm" label={t("common.retry")} onPress={load} />}>
            {t("assets.lifecycle.previewFailed")}
          </Alert>
        }
      >
        <If when={impact() !== null} else={<Spinner label={t("common.loading")} />}>
          <View class="gap-3">
            <SpecStrip
              items={[
                { label: t("assets.lifecycle.impactAssets"), value: known().assets },
                { label: t("assets.lifecycle.impactFiles"), value: known().files },
                { label: t("assets.lifecycle.impactSize"), value: formatBytes(known().bytes ?? 0) },
              ]}
            />
            <DefinitionList
              labelWidth={120}
              items={[
                {
                  label: t("assets.lifecycle.repositoriesLabel"),
                  value:
                    known()
                      .repositories?.map((repo) => repo.name ?? "")
                      .join(", ") || null,
                },
              ]}
            />
            <Text class="text-sm text-fg-muted">{t("assets.lifecycle.retention", { days: known().retention_days ?? 0 })}</Text>
          </View>
        </If>
      </If>
    </ConfirmDialog>
  );
}

export function AlbumPickDialog(props: { assetId: string; onClose: () => void }) {
  const albums = signal<AlbumOption[] | null>(null);
  const pendingId = signal<number | null>(null);
  const failure = signal("");
  void loadAlbums().then(albums.set, () => albums.set([]));
  async function pick(album: AlbumOption) {
    if (pendingId() !== null) return;
    pendingId.set(album.album_id!);
    failure.set("");
    try {
      await addToAlbum(album.album_id!, [props.assetId]);
      toast(t("settings.section.saved"), { tone: "success" });
      props.onClose();
    } catch (error) {
      failure.set(localizeAPIProblem(error, t("assets.viewer.addToAlbumFailed")));
    } finally {
      pendingId.set(null);
    }
  }
  return (
    <Dialog open title={t("assets.assetsPageHeader.addToAlbumModal.title")} dismissible={pendingId() === null} error={failure() || undefined} onClose={props.onClose}>
      {albums() === null ? (
        <Spinner label={t("common.loading")} />
      ) : albums()!.length === 0 ? (
        <Text class="text-sm text-fg-muted">{t("assets.assetsPageHeader.addToAlbumModal.noAlbumsFound")}</Text>
      ) : (
        <Group label={t("assets.assetsPageHeader.addToAlbumModal.title")}>
          {albums()!.map((album) => (
            <Row
              name={album.album_name ?? ""}
              action={<Button size="sm" label={t("assets.viewer.addToAlbum")} pending={pendingId() === album.album_id} disabled={pendingId() !== null} onPress={() => void pick(album)} />}
            />
          ))}
        </Group>
      )}
    </Dialog>
  );
}

// web/'s config/retryTasks.ts: the catalog stages a retry may name, per type.
const TASKS = [
  { key: "analyze", category: "metadata", types: ["PHOTO", "VIDEO", "AUDIO"] },
  { key: "derivatives", category: "media", types: ["PHOTO", "VIDEO"] },
  { key: "transcode", category: "media", types: ["VIDEO", "AUDIO"] },
  { key: "enrich", category: "ml", types: ["PHOTO", "VIDEO"] },
] as const;
const CATEGORIES = [
  { key: "metadata", label: () => t("exportModal.category.metadata") },
  { key: "media", label: () => t("exportModal.category.media") },
  { key: "ml", label: () => t("exportModal.category.ml") },
] as const;
const taskLabel = (key: string) => (t as unknown as (key: string) => string)(`exportModal.retryTasks.${key}.label`);
const taskDescription = (key: string) => (t as unknown as (key: string) => string)(`exportModal.retryTasks.${key}.description`);

export function RetryProcessingDialog(props: { assetId: string; type: string; onClose: () => void }) {
  const selected = signal<string[]>([]);
  const force = signal(false);
  const busy = signal(false);
  const failure = signal("");
  const tasks = TASKS.filter((task) => (task.types as readonly string[]).includes(props.type));
  async function submit() {
    busy.set(true);
    failure.set("");
    try {
      const { error, response } = await api.POST("/api/v1/assets/{id}/reprocess", {
        params: { path: { id: props.assetId } },
        body: { tasks: force() ? [] : selected(), force_full_retry: force() },
      } as never);
      if (!response.ok) throw error;
      toast(t("exportModal.retrySubmitted"), { tone: "success" });
      props.onClose();
    } catch (error) {
      failure.set(localizeAPIProblem(error, t("exportModal.retrySubmitFailed")));
    } finally {
      busy.set(false);
    }
  }
  return (
    <Dialog
      open
      title={t("exportModal.retryTitle")}
      description={tn("exportModal.selectedCount", selected().length)}
      dismissible={!busy()}
      error={failure() || undefined}
      onClose={() => (busy() ? undefined : props.onClose())}
      footer={[
        <Button variant="secondary" label={t("common.cancel")} disabled={busy()} onPress={props.onClose} />,
        <Button
          variant="primary"
          label={busy() ? t("exportModal.submitting") : t("exportModal.submitRetry")}
          pending={busy()}
          disabled={busy() || (!force() && selected().length === 0)}
          onPress={() => void submit()}
        />,
      ]}
    >
      {tasks.length === 0 ? <Text class="text-sm text-fg-muted">{t("exportModal.noRetryTasks")}</Text> : null}
      {CATEGORIES.map((category) => {
        const inCategory = tasks.filter((task) => task.category === category.key);
        return inCategory.length === 0 ? null : (
          <View class="gap-2">
            <LabelText>{category.label()}</LabelText>
            {inCategory.map((task) => (
              <View class="gap-0.5">
                <Checkbox
                  label={taskLabel(task.key)}
                  checked={selected().includes(task.key)}
                  disabled={busy() || force()}
                  onChange={(on) => selected.set(on ? [...new Set([...selected(), task.key])] : selected().filter((key) => key !== task.key))}
                />
                <Text class="pl-6 text-xs text-fg-muted">{taskDescription(task.key)}</Text>
              </View>
            ))}
          </View>
        );
      })}
      <View class="gap-0.5 border-t border-border pt-2">
        <Checkbox label={t("exportModal.forceFullRetry")} checked={force()} disabled={busy()} onChange={force.set} />
        <Text class="pl-6 text-xs text-fg-muted">{t("exportModal.forceFullRetryHint")}</Text>
      </View>
    </Dialog>
  );
}
