import { Link } from "react-router-dom";
import { Map as MapIcon } from "lucide-react";
import { Button, Skeleton } from "@lumilio/ui";
import { useBreadcrumbs } from "@/components/breadcrumbs";
import {
  CollectionState,
  CoverTile,
  EmptyState,
  LoadMore,
  TileGrid,
} from "@/components/collection";
import { PageHeader, TablePage } from "@/components/page";
import { useAuth } from "@/features/auth";
import { useBrowseScope } from "@/features/repositories";
import { assetUrls } from "@/lib/assets/assetUrls";
import { localizeAPIProblem } from "@/lib/http-commons/problem";
import { useI18n } from "@/lib/i18n.tsx";
import { formatPlaceQualifier, usePlaces } from "../../api/usePlaces";
import { ScopeSelect } from "../../components/ScopeSelect";

function PlaceTilesSkeleton() {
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

/** Places index: a Table page of named-place cover tiles grouped by city/region. */
export default function PlacesFlow() {
  const { t } = useI18n();
  const { user } = useAuth();
  const { scopedRepositoryId } = useBrowseScope();
  const query = usePlaces(scopedRepositoryId);

  const title = t("shell.nav.places", "Places");
  useBreadcrumbs([{ label: title }]);

  const places = query.data?.pages.flatMap((page) => page.places ?? []) ?? [];
  const total = query.data?.pages[0]?.total ?? places.length;
  const geocodingEnabled = query.data?.pages[0]?.geocoding_enabled ?? true;
  const status = query.isPending
    ? "loading"
    : query.isError && places.length === 0
      ? "error"
      : places.length === 0
        ? "empty"
        : "ready";

  const isAdmin = user?.role === "admin";

  return (
    <TablePage
      header={
        <PageHeader
          title={title}
          count={status === "ready" ? total : undefined}
          actions={
            <>
              <ScopeSelect />
              <Button
                variant="ghost"
                leadingIcon={<MapIcon />}
                render={<Link to="/collections/map" />}
              >
                {t("shell.nav.map", "Map")}
              </Button>
            </>
          }
        />
      }
    >
      <CollectionState
        status={status}
        loading={<PlaceTilesSkeleton />}
        empty={
          <EmptyState
            icon="places"
            title={
              geocodingEnabled
                ? t("collections.places.collectionEmptyTitle", "No named places yet")
                : t("collections.places.geocodingOffTitle", "Place names are turned off")
            }
            sentence={
              geocodingEnabled
                ? t(
                    "collections.places.collectionEmptySentence",
                    "Assets with GPS coordinates appear here grouped by city once resolved.",
                  )
                : t(
                    "collections.places.geocodingOffSentence",
                    "Turn on reverse geocoding for place names. GPS coordinates still appear on the Map.",
                  )
            }
            action={
              !geocodingEnabled && isAdmin ? (
                <Button variant="outline" render={<Link to="/settings/server" />}>
                  {t("collections.places.openServerSettings", "Open Server settings")}
                </Button>
              ) : (
                <Button variant="outline" render={<Link to="/collections/map" />}>
                  {t("collections.places.openMap", "Open Map")}
                </Button>
              )
            }
          />
        }
        error={{
          message: localizeAPIProblem(
            query.error,
            t,
            t("collections.places.clustersError", "The list of places could not be loaded."),
          ),
          onRetry: () => void query.refetch(),
        }}
      >
        <TileGrid aria-label={title}>
          {places.map((place) => {
            const key = place.place_key ?? "";
            const name = place.name || t("collections.untitled", "Untitled");
            const qualifier = formatPlaceQualifier(place);
            return (
              <CoverTile
                key={key}
                to={`/collections/places/${key}`}
                cover={
                  place.cover_asset_id
                    ? assetUrls.getThumbnailUrl(place.cover_asset_id, "medium")
                    : undefined
                }
                title={name}
                caption={qualifier || undefined}
                countLabel={t("collections.albumTile.assetCount", "{{count}} assets", {
                  count: place.asset_count ?? 0,
                })}
              />
            );
          })}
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
    </TablePage>
  );
}
