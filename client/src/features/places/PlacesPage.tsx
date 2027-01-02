// web/'s Places on the Table grammar: named places as cover tiles (TileList), each opening its assets, 60 at
// a time as the end nears, and Open Map.
import { user } from "../auth";
import { ScopeSelect } from "../repositories";
import { onLibraryChange } from "../../lib/libraryVersion";
import { browseRepositoryId } from "../../lib/preferences";
import { effect, signal, untracked } from "nsh";
import { t } from "nsh/i18n";
import { Button } from "lumilio-ui";
import { PageHeader, TablePage } from "../../components/page";
import { CollectionState, CoverTile, EmptyState, TileList } from "../../components/collection";
import { assetUrls } from "../../lib/assets";
import { tn } from "../../lib/i18n";
import { byOffset, createPagedList } from "../../lib/pagedList";
import { localizeAPIProblem } from "../../lib/problem";
import { listPlaces, placeQualifier, type Place } from "./api";

export function PlacesPage(props: { navigate: (path: string) => void }) {
  const geocoding = signal(true);
  const places = createPagedList({
    size: 60,
    most: 500,
    read: byOffset(async (offset, limit) => {
      const page = await listPlaces(offset, limit, browseRepositoryId() ?? undefined);
      geocoding.set(page.geocoding);
      return { items: page.places, total: page.total };
    }),
    key: (place: Place) => place.place_key,
    failed: (error) => localizeAPIProblem(error, t("collections.places.clustersError")),
  });
  effect(() => {
    browseRepositoryId();
    untracked(() => void places.start());
  });
  onLibraryChange(() => void places.again());
  return (
    <TablePage
      header={
        <PageHeader
          title={t("shell.nav.places")}
          count={places.status() === "ready" ? places.total() : undefined}
          actions={
            <>
              <ScopeSelect />
              <Button
                variant="ghost"
                size="sm"
                leadingIcon="lucide/map"
                label={places.status() === "empty" && (geocoding() || user()?.role !== "admin") ? t("shell.nav.map") : t("collections.places.openMap")}
                onPress={() => props.navigate("/collections/map")}
              />
            </>
          }
        />
      }
    >
      <CollectionState
        status={places.status()}
        empty={
          <EmptyState
            icon="places"
            part={geocoding() ? "explore" : undefined}
            title={geocoding() ? t("collections.places.collectionEmptyTitle") : t("collections.places.geocodingOffTitle")}
            sentence={geocoding() ? t("collections.places.collectionEmptySentence") : t("collections.places.geocodingOffSentence")}
            action={
              !geocoding() && user()?.role === "admin" ? (
                <Button label={t("collections.places.openServerSettings")} onPress={() => props.navigate("/settings/server")} />
              ) : (
                <Button label={t("collections.places.openMap")} onPress={() => props.navigate("/collections/map")} />
              )
            }
          />
        }
        error={{ message: places.failure(), onRetry: () => void places.start() }}
      >
        <TileList
          label={t("shell.nav.places")}
          testID="places-grid"
          each={places.items() ?? []}
          keyOf={(place) => place.place_key}
          hasMore={places.hasMore()}
          moreStatus={places.moreStatus()}
          onLoadMore={() => void places.more()}
        >
          {(place) => (
            <CoverTile
              onPress={() => props.navigate(`/collections/places/${encodeURIComponent(place().place_key)}`)}
              cover={place().cover_asset_id ? assetUrls.thumbnail(place().cover_asset_id!, "medium") : null}
              title={place().name || t("collections.untitled")}
              caption={placeQualifier(place()) || undefined}
              countLabel={tn("collections.albumTile.assetCount", place().asset_count ?? 0)}
            />
          )}
        </TileList>
      </CollectionState>
    </TablePage>
  );
}
