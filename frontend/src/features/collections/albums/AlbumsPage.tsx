// web/'s Albums index: cover tiles, each opening its album, and New album.
import { Image, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Empty, Heading, Spinner } from "lumilio-ui";
import { assetUrls } from "../../../lib/assets";
import { tn } from "../../../lib/i18n";
import { localizeAPIProblem } from "../../../lib/problem";
import { AlbumFormDialog } from "./AlbumFormDialog";
import { listAlbums, type Album } from "./api";

export function AlbumsPage(props: { navigate: (path: string) => void }) {
  const albums = signal<Album[] | null>(null);
  const total = signal(0);
  const failure = signal("");
  const loadingMore = signal(false);
  const creating = signal(false);
  async function load(offset: number) {
    loadingMore.set(offset > 0);
    try {
      const page = await listAlbums(offset);
      albums.set(offset === 0 ? page.albums : [...(albums() ?? []), ...page.albums]);
      total.set(page.total);
      failure.set("");
    } catch (error) {
      failure.set(localizeAPIProblem(error, t("collections.albumsLoadError")));
    } finally {
      loadingMore.set(false);
    }
  }
  void load(0);
  const name = (album: Album) => album.album_name?.trim() || t("collections.untitled");

  return (
    <View class="flex-1 gap-4">
      <View class="flex-row items-center gap-2">
        <View class="flex-1 flex-row items-baseline gap-2">
          <Heading level={1}>{t("collections.albums")}</Heading>
          {albums() && albums()!.length > 0 ? <Text class="text-sm text-fg-muted">{String(total())}</Text> : null}
        </View>
        <Button variant="primary" size="sm" leadingIcon="lucide/plus" label={t("collections.newAlbum")} onPress={() => creating.set(true)} />
      </View>
      {failure() && !albums()?.length ? (
        <Alert tone="danger" action={<Button size="sm" label={t("common.retry")} onPress={() => void load(0)} />}>{failure()}</Alert>
      ) : albums() === null ? (
        <Spinner label={t("common.loading")} />
      ) : albums()!.length === 0 ? (
        <Empty icon="albums" title={t("collections.emptyAlbums")} description={t("collections.emptyAlbumsSentence")} />
      ) : (
        <View accessibilityLabel={t("collections.albums")} class="flex-row flex-wrap gap-4">
          {albums()!.map((album) => {
            const cover = album.display_cover_asset_id ?? album.cover_asset_id;
            return (
              <View role="link" accessibilityLabel={name(album)} testID={`album-${album.album_id}`} onPress={() => props.navigate(`/collections/${album.album_id}`)} class="w-44 gap-1.5">
                <View class="size-44 overflow-hidden rounded-md bg-bg-sunken">
                  {cover ? <Image src={assetUrls.thumbnail(cover, "medium")} accessibilityElementsHidden class="size-44" style={{ objectFit: "cover" }} /> : null}
                </View>
                <Text class="text-sm font-medium text-fg">{name(album)}</Text>
                {album.album_type === "bio" ? <Text class="text-xs text-accent-text">{t("collections.albumDetails.bioClip.badge")}</Text> : null}
                <Text class="text-xs text-fg-muted">{tn("collections.albumTile.assetCount", album.asset_count ?? 0)}</Text>
              </View>
            );
          })}
        </View>
      )}
      {albums() && albums()!.length < total() ? (
        <Button variant="ghost" size="sm" label={t("collectionState.loadMore")} disabled={loadingMore()} onPress={() => void load(albums()!.length)} />
      ) : null}
      {creating() ? (
        <AlbumFormDialog onClose={() => creating.set(false)} onSaved={(album) => (album ? props.navigate(`/collections/${album.album_id}`) : void load(0))} />
      ) : null}
    </View>
  );
}
