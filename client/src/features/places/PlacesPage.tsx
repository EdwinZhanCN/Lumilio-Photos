// web/'s Places on the Table grammar: named places as cover tiles (TileList), each opening its assets, 60 at
// a time as the end nears, and Open Map.
import { user } from "../auth";
import { ScopeSelect } from "../repositories";
import { onLibraryChange } from "../../lib/libraryVersion";
import { browseRepositoryId } from "../../lib/preferences";
import { effect, signal } from "nsh";
import { t } from "nsh/i18n";
import { Button } from "lumilio-ui";
import { PageHeader, TablePage } from "../../components/page";
import { CollectionState, CoverTile, EmptyState, TileList, type CollectionStatus } from "../../components/collection";
import { assetUrls } from "../../lib/assets";
import { tn } from "../../lib/i18n";
import { localizeAPIProblem } from "../../lib/problem";
import { listPlaces, placeQualifier, type Place } from "./api";

export function PlacesPage(props: { navigate: (path: string) => void }) {
  const places = signal<Place[] | null>(null);
  const total = signal(0);
  const failure = signal("");
  const geocoding = signal(true);
  const loading = signal(false);
  let request = 0;
  /** `again` reads the loaded places again behind those shown, which stay after a failure too. */
  async function load(offset: number, again = false) {
    const mine = ++request;
    loading.set(true);
    if (!again) failure.set("");
    if (!offset && !again) places.set(null);
    try {
      const page = await listPlaces(offset, again ? Math.min(500, Math.max(60, places()?.length ?? 0)) : 60, browseRepositoryId() ?? undefined);
      if (mine !== request) return;
      geocoding.set(page.geocoding);
      places.set(offset === 0 ? page.places : [...(places() ?? []), ...page.places]);
      total.set(page.total);
      failure.set("");
    } catch (error) {
      if (mine === request && !again) failure.set(localizeAPIProblem(error, t("collections.places.clustersError")));
    } finally {
      if (mine === request) loading.set(false);
    }
  }
  effect(() => {
    void load(0);
  });
  onLibraryChange(() => void load(0, places() !== null));
  const status = (): CollectionStatus => (failure() && !places()?.length ? "error" : places() === null ? "loading" : places()!.length === 0 ? "empty" : "ready");
  return (
    <TablePage
      header={
        <PageHeader
          title={t("shell.nav.places")}
          count={places() && places()!.length > 0 ? total() : undefined}
          actions={
            <>
              <ScopeSelect />
              <Button
                variant="ghost"
                size="sm"
                leadingIcon="lucide/map"
                label={status() === "empty" && (geocoding() || user()?.role !== "admin") ? t("shell.nav.map") : t("collections.places.openMap")}
                onPress={() => props.navigate("/collections/map")}
              />
            </>
          }
        />
      }
    >
      <CollectionState
        status={status()}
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
        error={{ message: failure(), onRetry: () => void load(0) }}
      >
        <TileList
          label={t("shell.nav.places")}
          testID="places-grid"
          each={places() ?? []}
          keyOf={(place) => place.place_key}
          hasMore={(places()?.length ?? 0) < total()}
          moreStatus={loading() ? "pending" : failure() ? "error" : "idle"}
          onLoadMore={() => void load(places()?.length ?? 0)}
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
