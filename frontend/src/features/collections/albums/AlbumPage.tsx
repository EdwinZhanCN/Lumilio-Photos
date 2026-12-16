// web/'s album page: the album's wall (the Assets page in its album variant)
// under the album's name, created date and actions: Edit details, Share,
// Delete album; and Remove from this album for a selection.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Heading, Icon, IconButton } from "lumilio-ui";
import { ConfirmDialog, Menu } from "lumilio-ui/overlays";
import { tn } from "../../../lib/i18n";
import { effectiveLanguage } from "../../../lib/preferences";
import { localizeAPIProblem } from "../../../lib/problem";
import { toast } from "../../../lib/toast";
import { AssetsPage } from "../../assets";
import { ShareDialog } from "../../share";
import { AlbumFormDialog } from "./AlbumFormDialog";
import { deleteAlbum, getAlbum, removeFromAlbum, type Album } from "./api";

export function AlbumPage(props: { albumId: number; path: string; assetId?: string; navigate: (path: string, replace?: boolean) => void }) {
  const album = signal<Album | null>(null);
  const failed = signal(false);
  const dialog = signal<"edit" | "share" | "delete" | null>(null);
  const removing = signal<{ ids: string[]; done: () => void } | null>(null);
  const load = () => void getAlbum(props.albumId).then((value) => album.set(value), () => failed.set(true));
  load();
  const name = () => album()?.album_name?.trim() || t("collections.albumDetails.fallbackName");
  const created = () =>
    album()?.created_at ? t("collections.albumDetails.created", { date: new Intl.DateTimeFormat(effectiveLanguage(), { dateStyle: "long" }).format(new Date(album()!.created_at)) }) : "";

  async function remove() {
    const target = removing();
    if (!target) return;
    try {
      await removeFromAlbum(props.albumId, target.ids);
      target.done();
      load();
      toast(tn("collections.albumDetails.bulkActions.removeFromAlbum.success", target.ids.length), { tone: "success" });
    } catch {
      toast(t("collections.albumDetails.bulkActions.removeFromAlbum.error"), { tone: "danger" });
    }
  }
  async function destroy() {
    try {
      await deleteAlbum(props.albumId);
      toast(t("collections.messages.deleteSuccess"), { tone: "success" });
      props.navigate("/collections/albums", true);
    } catch (error) {
      toast(localizeAPIProblem(error, t("collections.messages.deleteError")), { tone: "danger" });
    }
  }

  return (
    <View class="flex-1">
      <AssetsPage
        path={props.path}
        assetId={props.assetId}
        navigate={props.navigate}
        albumId={props.albumId}
        header={(total) =>
          <View class="flex-1 flex-row items-start gap-2">
            <View class="min-w-0 flex-1 gap-0.5">
              {album()?.album_type === "bio" ? <Text class="text-xs text-accent-text">{t("collections.albumDetails.bioClip.badge")}</Text> : null}
              <View class="flex-row items-baseline gap-2">
                <Heading level={1}>{failed() ? t("collections.albumDetails.loadError") : name()}</Heading>
                {typeof total === "number" ? <Text class="text-sm text-fg-muted">{String(total)}</Text> : null}
              </View>
              {album()?.description ? <Text class="text-sm text-fg-muted">{album()!.description!}</Text> : null}
              {created() ? <Text class="text-xs text-fg-subtle">{created()}</Text> : null}
            </View>
            <Menu
              trigger={<IconButton size="sm" label={t("common.moreActions")} icon={<Icon name="lucide/ellipsis" />} disabled={!album()} onPress={() => undefined} />}
              items={[
                { id: "edit", label: t("collections.albumDetails.editDetails") },
                { id: "share", label: t("collections.albumDetails.shareAction") },
                { id: "delete", label: t("collections.albumDetails.delete"), destructive: true, separatorBefore: true },
              ]}
              onSelect={(id) => dialog.set(id as "edit" | "share" | "delete")}
            />
          </View>
        }
        selectionActions={{
          items: [{ id: "remove-from-album", label: t("collections.albumDetails.bulkActions.removeFromAlbum.label"), destructive: true }],
          onSelect: (_id, ids, done) => {
            if (ids.length > 0) removing.set({ ids, done });
          },
        }}
      />
      {dialog() === "edit" && album() ? <AlbumFormDialog album={album()!} onClose={() => dialog.set(null)} onSaved={load} /> : null}
      {dialog() === "share" ? <ShareDialog source={{ kind: "album", ref: String(props.albumId) }} defaultTitle={name()} onClose={() => dialog.set(null)} /> : null}
      <ConfirmDialog
        open={dialog() === "delete"}
        destructive
        title={t("collections.albumDetails.deleteTitle", { name: name() })}
        description={t("collections.albumDetails.deleteDescription")}
        confirmLabel={t("collections.albumDetails.deleteConfirm", { name: name() })}
        cancelLabel={t("common.cancel")}
        onConfirm={() => void destroy()}
        onClose={() => dialog.set(null)}
      />
      <ConfirmDialog
        open={removing() !== null}
        destructive
        title={t("collections.albumDetails.bulkActions.removeFromAlbum.confirmTitle")}
        description={removing() ? tn("collections.albumDetails.bulkActions.removeFromAlbum.confirmMessage", removing()!.ids.length) : ""}
        confirmLabel={t("collections.albumDetails.bulkActions.removeFromAlbum.label")}
        cancelLabel={t("common.cancel")}
        onConfirm={() => void remove()}
        onClose={() => removing.set(null)}
      />
    </View>
  );
}
