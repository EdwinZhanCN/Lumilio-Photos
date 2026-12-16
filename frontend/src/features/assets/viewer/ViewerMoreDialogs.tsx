// The viewer's More actions (web/'s AssetViewerActions): Add to album (one
// album picked from the list), Retry Processing (web/'s RetryProcessingDialog:
// the stages this asset's type supports, by category, or a forced full
// retry), and Move to Trash with web/'s AssetDeleteImpact (the catalog's
// preview; the delete rechecks every file). Share and View original need no
// dialog of theirs.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Spinner } from "lumilio-ui";
import { Checkbox } from "lumilio-ui/controls";
import { Dialog } from "lumilio-ui/overlays";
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
  const busy = signal(false);
  const load = () => {
    impact.set(null);
    void api.POST("/api/v1/assets/delete-impact" as never, { body: { asset_ids: [props.assetId] } } as never).then(
      ({ data, error }: { data?: unknown; error?: unknown }) => impact.set(error || !data ? "error" : (data as DeleteImpact)),
      () => impact.set("error"),
    );
  };
  load();
  async function confirm() {
    busy.set(true);
    failure.set("");
    try {
      await deleteAsset(props.assetId);
      props.onTrashed();
    } catch (error) {
      failure.set(localizeAPIProblem(error, t("delete.error")));
    } finally {
      busy.set(false);
    }
  }
  const ready = () => impact() !== null && impact() !== "error";
  return (
    <Dialog
      open
      role="alertdialog"
      title={t("delete.confirmTitle")}
      description={t("delete.confirmMessage", { filename: props.filename })}
      onClose={props.onClose}
      footer={[
        <Button variant="ghost" label={t("common.cancel")} onPress={props.onClose} />,
        <Button variant="danger" label={t("delete.confirm")} disabled={!ready() || busy()} onPress={() => void confirm()} />,
      ]}
    >
      {impact() === "error" ? (
        <Alert tone="danger" action={<Button size="sm" label={t("common.retry")} onPress={load} />}>{t("assets.lifecycle.previewFailed")}</Alert>
      ) : impact() === null ? (
        <Spinner label={t("common.loading")} />
      ) : (
        <View class="gap-3">
          <View web={{ element: "ul" }} accessibilityLabel={t("delete.confirmTitle")} class="flex-row gap-6">
            {[
              [t("assets.lifecycle.impactAssets"), String((impact() as DeleteImpact).assets ?? 0)],
              [t("assets.lifecycle.impactFiles"), String((impact() as DeleteImpact).files ?? 0)],
              [t("assets.lifecycle.impactSize"), formatBytes((impact() as DeleteImpact).bytes ?? 0)],
            ].map(([label, value]) => (
              <View web={{ element: "li" }} class="gap-0.5">
                <Text class="text-xs text-fg-muted">{label}</Text>
                <Text class="text-sm font-medium text-fg">{value}</Text>
              </View>
            ))}
          </View>
          {(impact() as DeleteImpact).repositories?.length ? (
            <View class="flex-row gap-3">
              <Text class="w-30 text-xs text-fg-muted">{t("assets.lifecycle.repositoriesLabel")}</Text>
              <Text class="flex-1 text-sm text-fg">{(impact() as DeleteImpact).repositories!.map((repo) => repo.name ?? "").join(", ")}</Text>
            </View>
          ) : null}
          <Text class="text-sm text-fg-muted">{t("assets.lifecycle.retention", { days: (impact() as DeleteImpact).retention_days ?? 0 })}</Text>
        </View>
      )}
      {failure() ? <Alert tone="danger">{failure()}</Alert> : null}
    </Dialog>
  );
}

export function AlbumPickDialog(props: { assetId: string; onClose: () => void }) {
  const albums = signal<AlbumOption[] | null>(null);
  const busy = signal(false);
  void loadAlbums().then(albums.set, () => albums.set([]));
  async function pick(album: AlbumOption) {
    busy.set(true);
    try {
      await addToAlbum(album.album_id!, [props.assetId]);
      toast(t("settings.section.saved"), { tone: "success" });
      props.onClose();
    } catch (error) {
      toast(localizeAPIProblem(error, t("photoExport.failed")), { tone: "danger" });
    } finally {
      busy.set(false);
    }
  }
  return (
    <Dialog open title={t("exportModal.addToAlbum")} onClose={props.onClose} footer={<Button variant="ghost" label={t("common.cancel")} onPress={props.onClose} />}>
      {albums() === null ? (
        <Spinner label={t("common.loading")} />
      ) : (
        <View web={{ element: "ul" }} accessibilityLabel={t("exportModal.addToAlbum")}>
          {albums()!.map((album) => (
            <View web={{ element: "li" }} role="button" accessibilityLabel={album.album_name ?? ""} disabled={busy()} onPress={() => void pick(album)} class="rounded-md px-3 py-2">
              <Text class="text-sm text-fg">{album.album_name ?? ""}</Text>
            </View>
          ))}
        </View>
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
      const { error, response } = await api.POST("/api/v1/assets/{id}/reprocess", { params: { path: { id: props.assetId } }, body: { tasks: force() ? [] : selected(), force_full_retry: force() } } as never);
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
      onClose={() => (busy() ? undefined : props.onClose())}
      footer={[
        <Button variant="ghost" label={t("common.cancel")} disabled={busy()} onPress={props.onClose} />,
        <Button variant="primary" label={busy() ? t("exportModal.submitting") : t("exportModal.submitRetry")} disabled={busy() || (!force() && selected().length === 0)} onPress={() => void submit()} />,
      ]}
    >
      {failure() ? <Alert tone="danger">{failure()}</Alert> : null}
      {tasks.length === 0 ? <Text class="text-sm text-fg-muted">{t("exportModal.noRetryTasks")}</Text> : null}
      {CATEGORIES.map((category) => {
        const inCategory = tasks.filter((task) => task.category === category.key);
        return inCategory.length === 0 ? null : (
          <View class="gap-2">
            <Text class="text-xs font-medium text-fg-subtle">{category.label()}</Text>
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
