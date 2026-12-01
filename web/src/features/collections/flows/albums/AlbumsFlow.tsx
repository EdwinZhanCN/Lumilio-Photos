import { useState } from "react";
import { Plus } from "lucide-react";
import { Button, Skeleton } from "@lumilio/ui";
import { TablePage, PageHeader } from "@/components/page";
import {
  CollectionState,
  CoverTile,
  EmptyState,
  LoadMore,
  TileGrid,
} from "@/components/collection";
import { useBreadcrumbs } from "@/components/breadcrumbs";
import { useBrowseScope } from "@/features/repositories";
import { useI18n } from "@/lib/i18n.tsx";
import { localizeProblem } from "@/lib/http-commons/problem";
import { useAlbums } from "../../api/useAlbums";
import { ScopeSelect } from "../../components/ScopeSelect";
import AlbumFormModal from "./components/AlbumFormModal";

function AlbumTilesSkeleton() {
  return (
    <TileGrid>
      {Array.from({ length: 8 }, (_, index) => (
        <div key={index} className="flex flex-col gap-2">
          <Skeleton className="aspect-square w-full" />
          <Skeleton className="h-4 w-24" />
        </div>
      ))}
    </TileGrid>
  );
}

/** Albums index: a Table page of cover tiles. "New album" is the one header action. */
export default function Albums() {
  const { t } = useI18n();
  const { scopedRepositoryId } = useBrowseScope();
  const [createOpen, setCreateOpen] = useState(false);
  const query = useAlbums(t, scopedRepositoryId);

  useBreadcrumbs([{ label: t("collections.albums", "Albums") }]);

  const albums = query.data?.pages.flatMap((page) => page.albums) ?? [];
  const total = query.data?.pages[0]?.total ?? albums.length;
  const status = query.isPending
    ? "loading"
    : query.isError && albums.length === 0
      ? "error"
      : albums.length === 0
        ? "empty"
        : "ready";

  return (
    <TablePage
      header={
        <PageHeader
          title={t("collections.albums", "Albums")}
          count={status === "ready" ? total : undefined}
          actions={
            <>
              <ScopeSelect />
              <Button variant="ink" leadingIcon={<Plus />} onClick={() => setCreateOpen(true)}>
                {t("collections.newAlbum", "New album")}
              </Button>
            </>
          }
        />
      }
    >
      <CollectionState
        status={status}
        loading={<AlbumTilesSkeleton />}
        empty={
          <EmptyState
            icon="albums"
            title={t("collections.emptyAlbums", "No albums yet")}
            sentence={t(
              "collections.emptyAlbumsSentence",
              "Albums you make appear here, each with the cover you chose.",
            )}
          />
        }
        error={{
          message: localizeProblem(
            query.error,
            t,
            t("collections.albumsLoadError", "Albums could not be loaded."),
          ),
          onRetry: () => void query.refetch(),
        }}
      >
        <TileGrid aria-label={t("collections.albums", "Albums")}>
          {albums.map((album) => (
            <CoverTile
              key={album.id}
              to={`/collections/${album.id}`}
              cover={album.coverImages?.[0]}
              title={album.name}
              caption={
                album.albumType === "bio"
                  ? t("collections.albumDetails.bioClip.badge", "Field guide")
                  : undefined
              }
              countLabel={t("collections.albumTile.assetCount", "{{count}} assets", {
                count: album.imageCount ?? 0,
              })}
            />
          ))}
        </TileGrid>
        {query.hasNextPage ? (
          <LoadMore
            status={
              query.isFetchNextPageError ? "error" : query.isFetchingNextPage ? "pending" : "idle"
            }
            onLoadMore={() => void query.fetchNextPage()}
          />
        ) : null}
      </CollectionState>
      <AlbumFormModal open={createOpen} mode="create" onClose={() => setCreateOpen(false)} />
    </TablePage>
  );
}
