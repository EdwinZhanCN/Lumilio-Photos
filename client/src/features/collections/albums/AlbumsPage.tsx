// web/'s Albums index (AlbumsFlow) on the Table grammar: a PageHeader with the
// count, the Repository scope and New album, then cover tiles (CoverTile in a
// TileList), each opening its album, through CollectionState; the next page
// loads as the end nears. The list follows the browse scope (web/'s
// useAlbums(repositoryId)).
import { effect, signal, untracked, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, Skeleton } from "lumilio-ui";
import { PageHeader, TablePage } from "../../../components/page";
import { CollectionState, CoverTile, EmptyState, TileList, type CollectionStatus } from "../../../components/collection";
import { assetUrls } from "../../../lib/assets";
import { useBreadcrumbs } from "../../../lib/breadcrumbs";
import { tn } from "../../../lib/i18n";
import { onLibraryChange } from "../../../lib/libraryVersion";
import { browseRepositoryId } from "../../../lib/preferences";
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
  const albums = signal<Album[] | null>(null);
  const total = signal(0);
  const failure = signal("");
  const moreFailed = signal(false);
  const loadingMore = signal(false);
  const creating = signal(false);
  // Only the latest load counts: a new scope supersedes a page in flight.
  let generation = 0;
  /** One page, or from the start as many as `count`. */
  async function load(offset: number, count = ALBUMS_PAGE) {
    const mine = offset === 0 ? ++generation : generation;
    // Nothing is written before the first await: the scope effect calls this.
    if (offset > 0) loadingMore.set(true);
    try {
      const scope = browseRepositoryId() ?? undefined;
      const page = await listAlbums(offset, scope, count);
      while (mine === generation && page.albums.length < Math.min(count, page.total)) {
        const next = await listAlbums(offset + page.albums.length, scope, count - page.albums.length);
        if (next.albums.length === 0) break;
        page.albums.push(...next.albums);
      }
      if (mine !== generation) return;
      albums.set(offset === 0 ? page.albums : [...(albums() ?? []), ...page.albums]);
      total.set(page.total);
      failure.set("");
      moreFailed.set(false);
    } catch (error) {
      if (mine !== generation) return;
      if (offset > 0) moreFailed.set(true);
      else failure.set(localizeAPIProblem(error, t("collections.albumsLoadError")));
    } finally {
      if (mine === generation) loadingMore.set(false);
    }
  }
  // web/'s useAlbums keys on the browse scope: a new scope loads again.
  effect(() => {
    browseRepositoryId();
    untracked(() => void load(0));
  });
  // The pages loaded, and the next one where it was on its way.
  onLibraryChange(() => void load(0, Math.max(ALBUMS_PAGE, (albums()?.length ?? 0) + (loadingMore() ? ALBUMS_PAGE : 0))));
  const name = (album: Album) => album.album_name?.trim() || t("collections.untitled");

  const status = (): CollectionStatus => (failure() && !albums()?.length ? "error" : albums() === null ? "loading" : albums()!.length === 0 ? "empty" : "ready");
  return (
    <TablePage
      header={
        <PageHeader
          title={t("collections.albums")}
          count={status() === "ready" ? total() : undefined}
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
        status={status()}
        loading={<AlbumTilesSkeleton />}
        empty={<EmptyState icon="albums" part="collections" title={t("collections.emptyAlbums")} sentence={t("collections.emptyAlbumsSentence")} />}
        error={{ message: failure(), onRetry: () => void load(0) }}
      >
        <TileList
          label={t("collections.albums")}
          testID="albums-grid"
          each={albums() ?? []}
          keyOf={(album) => String(album.album_id)}
          hasMore={(albums()?.length ?? 0) < total()}
          moreStatus={loadingMore() ? "pending" : moreFailed() ? "error" : "idle"}
          onLoadMore={() => void load(albums()?.length ?? 0)}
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
        <AlbumFormDialog onClose={() => creating.set(false)} onSaved={() => void load(0)} />
      </If>
    </TablePage>
  );
}
