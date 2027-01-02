// web/'s album page (AlbumDetailsFlow): the album's wall (the Assets page in
// its album variant) under one PageHeader: the Field guide eyebrow, the
// album's name and asset count, its description (or the date it was made),
// and a menu of Edit details, Share, Run field guide recognition (a field
// guide only) and Delete album. Remove from this album acts on a selection.
// An album spans Repositories, so the browse scope never filters it.
import { signal, View } from "nsh";
import { t } from "nsh/i18n";
import { Icon, IconButton } from "lumilio-ui";
import { ConfirmDialog, Menu, type MenuEntry } from "lumilio-ui/overlays";
import { PageHeader, TablePage } from "../../../components/page";
import { CollectionState } from "../../../components/collection";
import { useBreadcrumbs } from "../../../lib/breadcrumbs";
import { tn } from "../../../lib/i18n";
import { libraryChanged, onLibraryChange } from "../../../lib/libraryVersion";
import { effectiveLanguage } from "../../../lib/preferences";
import { localizeAPIProblem } from "../../../lib/problem";
import { toast } from "../../../lib/toast";
import { AssetsPage } from "../../assets";
import { ShareDialog } from "../../share";
import { AlbumFormDialog } from "./AlbumFormDialog";
import { deleteAlbum, getAlbum, rebuildFieldGuide, removeFromAlbum, type Album } from "./api";

export function AlbumPage(props: { albumId: number; path: string; assetId?: string; navigate: (path: string, replace?: boolean) => void }) {
  const album = signal<Album | null>(null);
  const failure = signal("");
  const dialog = signal<"edit" | "share" | "delete" | null>(null);
  const deleteFailure = signal("");
  const removing = signal<{ ids: string[]; done: () => void } | null>(null);
  const rebuilding = signal(false);
  const load = () =>
    void getAlbum(props.albumId).then(
      (value) => {
        album.set(value);
        failure.set("");
      },
      (error) => failure.set(localizeAPIProblem(error, t("collections.albumDetails.loadError"))),
    );
  load();
  onLibraryChange(load);
  const name = () => album()?.album_name || t("collections.albumDetails.fallbackName");
  useBreadcrumbs(() => [{ label: t("collections.albums"), to: "/collections/albums" }, { label: name() }]);
  const bio = () => album()?.album_type === "bio";
  // web/'s facts: the description, or else the day the album was made.
  const facts = () => {
    const current = album();
    if (current?.description?.trim()) return current.description;
    if (!current?.created_at) return undefined;
    return t("collections.albumDetails.created", { date: new Intl.DateTimeFormat(effectiveLanguage(), { dateStyle: "long" }).format(new Date(current.created_at)) });
  };

  async function remove() {
    const target = removing();
    if (!target) return;
    try {
      await removeFromAlbum(props.albumId, target.ids);
    } catch (error) {
      toast(t("collections.albumDetails.bulkActions.removeFromAlbum.error"), { tone: "danger" });
      throw error;
    }
    target.done();
    toast(tn("collections.albumDetails.bulkActions.removeFromAlbum.success", target.ids.length), { tone: "success" });
  }
  async function destroy() {
    deleteFailure.set("");
    try {
      await deleteAlbum(props.albumId);
    } catch (error) {
      // web/: the failure is shown inside the dialog, which stays open.
      deleteFailure.set(localizeAPIProblem(error, t("collections.messages.deleteError")));
      throw error;
    }
    toast(t("collections.messages.deleteSuccess"), { tone: "success" });
    libraryChanged();
    props.navigate("/collections/albums", true);
  }
  async function rebuild() {
    rebuilding.set(true);
    try {
      const queued = await rebuildFieldGuide(props.albumId);
      toast(tn("collections.albumDetails.bioClip.success", queued), { tone: "success" });
    } catch {
      toast(t("collections.albumDetails.bioClip.error"), { tone: "danger" });
    } finally {
      rebuilding.set(false);
    }
  }

  const menu = (): MenuEntry[] => [
    { id: "edit", label: t("collections.albumDetails.editDetails"), icon: "lucide/pencil" },
    { id: "share", label: t("collections.albumDetails.shareAction"), icon: "lucide/share-2" },
    ...(bio()
      ? [
          {
            id: "rebuild",
            label: rebuilding() ? t("collections.albumDetails.bioClip.running") : t("collections.albumDetails.bioClip.action"),
            icon: rebuilding() ? ("lucide/refresh-ccw" as const) : ("lucide/bird" as const),
            disabled: rebuilding(),
          },
        ]
      : []),
    { id: "delete", label: t("collections.albumDetails.delete"), icon: "lucide/trash-2", destructive: true, separatorBefore: true },
  ];
  const header = () => (
    <PageHeader
      eyebrow={bio() ? t("collections.albumDetails.bioClip.badge") : undefined}
      named
      title={name()}
      count={album()?.asset_count}
      facts={facts()}
      actions={
        <Menu
          trigger={<IconButton label={t("common.moreActions")} icon={<Icon name="lucide/ellipsis" />} disabled={!album()} onPress={() => undefined} />}
          items={menu()}
          onSelect={(id) => {
            if (id === "rebuild") void rebuild();
            else {
              if (id === "delete") deleteFailure.set("");
              dialog.set(id as "edit" | "share" | "delete");
            }
          }}
        />
      }
    />
  );

  return (
    <View class="flex-1">
      <If
        when={failure() && !album()}
        else={
          <AssetsPage
            path={props.path}
            assetId={props.assetId}
            navigate={props.navigate}
            albumId={props.albumId}
            header={() => header()}
            selectionActions={{
              items: [{ id: "remove-from-album", label: t("collections.albumDetails.bulkActions.removeFromAlbum.label"), icon: "lucide/folder-minus", destructive: true }],
              onSelect: (_id, ids, done) => {
                if (ids.length > 0) removing.set({ ids, done });
              },
            }}
          />
        }
      >
        {/* web/: the album could not be loaded, so its wall is not shown; one that could stays when it cannot be read again. */}
        <TablePage header={header()}>
          <CollectionState status="error" empty={null} error={{ message: failure(), onRetry: load }} />
        </TablePage>
      </If>
      {dialog() === "edit" && album() ? <AlbumFormDialog album={album()!} onClose={() => dialog.set(null)} onSaved={libraryChanged} /> : null}
      {dialog() === "share" ? <ShareDialog source={{ kind: "album", ref: String(props.albumId) }} defaultTitle={album()?.album_name} onClose={() => dialog.set(null)} /> : null}
      <ConfirmDialog
        open={dialog() === "delete"}
        destructive
        title={t("collections.albumDetails.deleteTitle", { name: name() })}
        description={t("collections.albumDetails.deleteDescription")}
        confirmLabel={t("collections.albumDetails.deleteConfirm", { name: name() })}
        cancelLabel={t("common.cancel")}
        error={deleteFailure() || undefined}
        onConfirm={destroy}
        onClose={() => dialog.set(null)}
      />
      <ConfirmDialog
        open={removing() !== null}
        destructive
        title={t("collections.albumDetails.bulkActions.removeFromAlbum.confirmTitle")}
        description={removing() ? tn("collections.albumDetails.bulkActions.removeFromAlbum.confirmMessage", removing()!.ids.length) : ""}
        confirmLabel={t("collections.albumDetails.bulkActions.removeFromAlbum.label")}
        cancelLabel={t("common.cancel")}
        onConfirm={remove}
        onClose={() => removing.set(null)}
      />
    </View>
  );
}
