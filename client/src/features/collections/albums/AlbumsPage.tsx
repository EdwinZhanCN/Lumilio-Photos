// web/'s Albums index (AlbumsFlow) on the Table grammar: a PageHeader with the
// count, the Repository scope and New album, then cover tiles (CoverTile in a
// TileList), each opening its album, through CollectionState; the next page
// loads as the end nears. The list follows the browse scope (web/'s
// useAlbums(repositoryId)).
import { effect, signal, untracked, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, Skeleton } from "lumilio-ui";
import { PageHeader, TablePage } from "../../../components/page";
import { CollectionState, CoverTile, EmptyState, TileList } from "../../../components/collection";
import { assetUrls } from "../../../lib/assets";
import { useBreadcrumbs } from "../../../lib/breadcrumbs";
import { tn } from "../../../lib/i18n";
import { onLibraryChange } from "../../../lib/libraryVersion";
import { browseRepositoryId } from "../../../lib/preferences";
import { byOffset, createPagedList } from "../../../lib/pagedList";
import { localizeAPIProblem } from "../../../lib/problem";
import { ScopeSelect } from "../../repositories";
import { AlbumFormDialog } from "./AlbumFormDialog";
import { ALBUMS_PAGE, listAlbums, type Album } from "./api";

const SLEEVES = Array.from({ length: 8 }, (_, i) => i);

/** web/'s AlbumTilesSkeleton: eight square sleeves, each with a title bar, in the albums' own columns. */
function AlbumTilesSkeleton() {
  return (
    <TileList each={SLEEVES} keyOf={(i) => String(i)} itemHeight={(width) => width + 24}>
      {() => (
        <View class="min-w-0 gap-2">
          <View accessibilityElementsHidden class="w-full rounded-md bg-bg-sunken" style={{ aspectRatio: 1 }} />
          <Skeleton width={96} height={16} />
        </View>
      )}
    </TileList>
  );
}

export function AlbumsPage(props: { navigate: (path: string) => void }) {
  useBreadcrumbs(() => [{ label: t("collections.albums") }]);
  const creating = signal(false);
  const albums = createPagedList({
    size: ALBUMS_PAGE,
    read: byOffset((offset, limit) => listAlbums(offset, browseRepositoryId() ?? undefined, limit).then((page) => ({ items: page.albums, total: page.total }))),
    key: (album: Album) => album.album_id,
    failed: (error) => localizeAPIProblem(error, t("collections.albumsLoadError")),
  });
  // web/'s useAlbums keys on the browse scope: a new scope loads again.
  effect(() => {
    browseRepositoryId();
    untracked(() => void albums.start());
  });
  onLibraryChange(() => void albums.again());
  const name = (album: Album) => album.album_name?.trim() || t("collections.untitled");

  return (
    <TablePage
      header={
        <PageHeader
          title={t("collections.albums")}
          count={albums.status() === "ready" ? albums.total() : undefined}
          actions={
            <>
              <ScopeSelect />
              <Button variant="primary" leadingIcon="lucide/plus" label={t("collections.newAlbum")} onPress={() => creating.set(true)} />
            </>
          }
        />
      }
    >
      <CollectionState
        status={albums.status()}
        loading={<AlbumTilesSkeleton />}
        empty={<EmptyState icon="albums" part="collections" title={t("collections.emptyAlbums")} sentence={t("collections.emptyAlbumsSentence")} />}
        error={{ message: albums.failure(), onRetry: () => void albums.start() }}
      >
        <TileList
          label={t("collections.albums")}
          testID="albums-grid"
          each={albums.items() ?? []}
          keyOf={(album) => String(album.album_id)}
          hasMore={albums.hasMore()}
          moreStatus={albums.moreStatus()}
          onLoadMore={() => void albums.more()}
        >
          {(album) => {
            const cover = () => album().display_cover_asset_id ?? album().cover_asset_id;
            return (
              <CoverTile
                testID={`album-${album().album_id}`}
                onPress={() => props.navigate(`/collections/${album().album_id}`)}
                cover={cover() ? assetUrls.thumbnail(cover()!, "medium") : null}
                title={name(album())}
                caption={album().album_type === "bio" ? t("collections.albumDetails.bioClip.badge") : undefined}
                countLabel={tn("collections.albumTile.assetCount", album().asset_count ?? 0)}
              />
            );
          }}
        </TileList>
      </CollectionState>
      <If when={creating()}>
        {/* web/ stays on the index after creating: the list loads again with the new album. */}
        <AlbumFormDialog onClose={() => creating.set(false)} onSaved={() => void albums.again()} />
      </If>
    </TablePage>
  );
}
