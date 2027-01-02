// web/'s MapFlow: the map (src/platform/map, Leaflet in the page on the web)
// with the photographs of what it shows, and a panel of them. It starts at
// the URL's viewport, else at the first named place, and fits the first
// photographs; each move updates the URL and asks for the photographs there.
// A marker selects its photographs (the panel lists them, Zoom to fits the
// map to them); a press on the bare map clears the selection.
import { cleanup, computed, effect, Image, linkedSignal, resource, signal, Text, untracked, View } from "nsh";
import { t } from "nsh/i18n";
import { DefinitionList } from "../../components/ledger";
import { SidePanel, WorkbenchPage } from "../../components/page";
import { EmptyState, LoadMore } from "../../components/collection";
import { Alert, Button, FilterChips, Heading, Icon, IconButton, Link, Spinner } from "lumilio-ui";
import { assetUrls, refreshMediaToken } from "../../lib/assets";
import { localizeAPIProblem } from "../../lib/problem";
import { api } from "../../lib/session";
import { MapView, type MapPhoto, type MapRef, type MapSelection, type MapViewport } from "../../platform/map";
import { ScopeSelect } from "../repositories";
import { browseRepositoryId } from "../../lib/preferences";
import { libraryVersion } from "../../lib/libraryVersion";
import { PageActive } from "../../lib/pageActive";

const wrap = (lng: number) => {
  const wrapped = ((((lng + 180) % 360) + 360) % 360) - 180;
  return wrapped === -180 && lng > 0 ? 180 : wrapped;
};
/** web/'s normalizeViewportBBox: [-180, 180] longitudes (west > east across the antimeridian), clamped latitudes. */
export function normalizeBox(v: Pick<MapViewport, "west" | "south" | "east" | "north">) {
  const south = Math.max(-90, Math.min(90, v.south));
  const north = Math.max(south, Math.min(90, v.north));
  if (v.east - v.west >= 360) return { west: -180, south, east: 180, north };
  return { west: wrap(v.west), south, east: wrap(v.east), north };
}
const number = (value: string | null, min: number, max: number) => {
  const n = value === null ? NaN : Number(value);
  return Number.isFinite(n) && n >= min && n <= max ? n : null;
};

const WORLD: MapViewport = { west: -180, south: -90, east: 180, north: 90, lat: 0, lng: 0, zoom: 0 };

type Cluster = { photo_count?: number; centroid_latitude: number; centroid_longitude: number };

export function MapPage(props: { narrow: boolean; path: string; navigate: (path: string, replace?: boolean) => void }) {
  const shown = PageActive();
  const query = untracked(() => new URLSearchParams(props.path.split("?")[1] ?? ""));
  const lat = number(query.get("lat"), -90, 90);
  const lng = number(query.get("lng"), -180, 180);
  const zoom = number(query.get("zoom"), 1, 20);
  const view = lat !== null && lng !== null ? { lat, lng, zoom: zoom ?? 10 } : null;
  let map: MapRef | null = null;
  let request = 0;
  let viewport: MapViewport | undefined;

  // What the map shows starts over with the Repository scope (web/ keys its
  // map by the scope): the map is made again once the scope's places load.
  const perScope = <T,>(start: T) =>
    linkedSignal<T>(() => {
      browseRepositoryId();
      return start;
    });
  const photos = perScope<MapPhoto[]>([]);
  const total = perScope(0);
  const selection = perScope<MapSelection | null>(null);
  const selectionName = signal("");
  const pending = perScope(true);
  const problem = perScope("");
  const ready = perScope(false);
  const visible = computed(() => {
    const area = selection();
    if (!area) return photos();
    const ids = new Set(area.ids);
    return photos().filter((photo) => ids.has(photo.id));
  });

  /** `quiet` asks again behind what is shown, which stays until the answer, and after a failure. */
  async function showPhotos(v: MapViewport, offset = 0, quiet = false) {
    const mine = ++request;
    const scope = browseRepositoryId();
    viewport = v;
    if (!quiet) {
      pending.set(true);
      problem.set("");
    }
    // A hidden map must not take the user to its page.
    if (!offset && !quiet && shown()) props.navigate(`/collections/map?lat=${v.lat.toFixed(5)}&lng=${v.lng.toFixed(5)}&zoom=${v.zoom}`, true);
    try {
      await refreshMediaToken();
      // A newer move, or another scope, asked since.
      if (mine !== request || scope !== browseRepositoryId()) return;
      const { data, error } = await api.GET("/api/v1/assets/map-points", {
        params: { query: { limit: 1000, offset, repository_id: scope ?? undefined, ...normalizeBox(v) } },
      });
      if (mine !== request || scope !== browseRepositoryId()) return;
      if (!data) throw error;
      const page = data.points.map((p) => ({
        id: p.asset_id,
        lat: p.gps_latitude,
        lng: p.gps_longitude,
        title: p.original_filename ?? "",
        thumb: assetUrls.thumbnail(p.asset_id, "small"),
        place: p.place_name,
      }));
      const next = offset ? photos().concat(page) : page;
      photos.set(next);
      total.set(data.total ?? next.length);
      problem.set("");
    } catch (error) {
      if (mine === request && !quiet) problem.set(localizeAPIProblem(error, t("home.errors.unknown")));
    } finally {
      if (mine === request) pending.set(false);
    }
  }

  // Every page of the scope's places: the first is where the map starts, and
  // together they say how many photographs have a position.
  const clusters = resource(
    () => browseRepositoryId() ?? "all",
    async (scope) => {
      const result: Cluster[] = [];
      for (;;) {
        const { data, error } = await api.GET("/api/v1/locations/clusters", { params: { query: { limit: 500, offset: result.length, repository_id: scope === "all" ? undefined : scope } } });
        if (!data) throw new Error(localizeAPIProblem(error, t("collections.places.clustersError")));
        result.push(...data.clusters);
        if (!data.clusters.length || result.length >= (data.total ?? result.length)) return { scope, places: result };
      }
    },
  );
  const places = () => clusters()?.places;
  const located = computed(() => places()?.reduce((sum, p) => sum + (p.photo_count ?? 0), 0) ?? 0);
  const failure = computed(() => {
    const err = clusters.error();
    return err ? localizeAPIProblem(err, t("collections.places.clustersError")) : "";
  });
  // Only until this scope's places are there: asked for again, they leave the map as it is.
  const loading = computed(() => !failure() && clusters()?.scope !== (browseRepositoryId() ?? "all"));
  // GPS points can be available before the Server has grouped them into places.
  const empty = computed(() => !loading() && !failure() && places()?.length === 0 && !pending() && !problem() && photos().length === 0);
  const hasMap = computed(() => !loading() && !empty());
  const center = () => {
    const first = places()?.[0];
    return first ? { lat: first.centroid_latitude, lng: first.centroid_longitude, zoom: 10 } : null;
  };

  // The Shell keeps this page while another shows, and the library changes
  // meanwhile. An empty page has no map to say where it looks: it asks for
  // photographs anywhere.
  let first = true;
  effect(() => {
    libraryVersion();
    if (!shown() || first) return void (first = false);
    // Asking writes signals: after this reactive pass.
    let gone = false;
    cleanup(() => (gone = true));
    queueMicrotask(() => {
      if (gone) return;
      clusters.refetch();
      const look = empty() ? WORLD : viewport;
      if (look) void showPhotos(look, 0, !pending());
    });
  });

  const loadMore = () => viewport && void showPhotos(viewport, photos().length);
  // A selection is named when it is made, by the places of its photographs, the
  // most photographed first: moving the map takes them off it, not its name.
  function select(area: MapSelection | null) {
    const ids = new Set(area?.ids);
    const places = new Map<string, { name: string; count: number }>();
    for (const { id, place } of photos()) {
      if (!place || !ids.has(id)) continue;
      const key = place.toLowerCase();
      places.set(key, { name: place, count: (places.get(key)?.count ?? 0) + 1 });
    }
    const names = [...places.values()].sort((a, b) => b.count - a.count).map(({ name }) => name);
    selectionName.set(names.slice(0, 3).join(", "));
    selection.set(area);
  }
  function zoomSelection() {
    const area = selection();
    if (area) map?.fitBounds(area);
  }
  const panel = () => (
    <SidePanel
      title={selection() ? t("collections.places.panel.selectedTitle") : t("collections.places.panel.visibleTitle")}
      stacked={props.narrow}
      actions={selection() ? <Button size="sm" variant="ghost" leadingIcon="lucide/zoom-in" label={t("collections.places.panel.zoomTo")} onPress={zoomSelection} /> : null}
    >
      <If when={selection()}>
        <FilterChips
          chips={[
            { key: "selection", label: selectionName() || t("collections.places.panel.selectionChip"), onRemove: () => selection.set(null), removeLabel: t("collections.places.panel.clearSelection") },
          ]}
        />
      </If>
      <DefinitionList
        items={[
          { label: t("collections.places.panel.assets"), value: selection() ? visible().length : total() },
          ...(selection()
            ? [
                { label: t("collections.places.panel.latitude"), value: ((selection()!.south + selection()!.north) / 2).toFixed(5) },
                { label: t("collections.places.panel.longitude"), value: ((selection()!.west + selection()!.east) / 2).toFixed(5) },
              ]
            : []),
        ]}
      />
      <If when={visible().length === 0}>
        <If when={pending()}>
          <Spinner label={t("common.loading")} />
        </If>
        <If when={problem()}>
          <Alert tone="danger" action={<Button label={t("common.retry")} onPress={loadMore} />}>
            {problem()}
          </Alert>
        </If>
        <If when={!pending() && !problem()}>
          <EmptyState
            icon="places"
            action={selection() ? <Button size="sm" label={t("collectionState.filteredEmpty.clear")} onPress={() => selection.set(null)} /> : undefined}
            title={selection() ? t("collections.places.panel.filteredTitle") : t("collections.places.panel.emptyTitle")}
            sentence={selection() ? t("collections.places.panel.filteredSentence") : t("collections.places.panel.emptySentence")}
          />
        </If>
      </If>
      <View class="flex-row flex-wrap">
        <Each of={visible()} key={(photo) => photo.id}>
          {(photo) => (
            <View class={props.narrow ? "w-1/2 p-px" : "w-1/4 p-px"} style={{ aspectRatio: 1 }}>
              <Link label={photo().title || photo().id} feedback="opacity" class="flex-1 bg-bg-sunken" onPress={() => props.navigate(`/assets/${photo().id}`)}>
                <Image src={photo().thumb} style={{ width: "100%", height: "100%", objectFit: "cover" }} accessibilityElementsHidden />
              </Link>
            </View>
          )}
        </Each>
      </View>
      <If when={photos().length > 0 && photos().length < total()}>
        <LoadMore status={pending() ? "pending" : problem() ? "error" : "idle"} onLoadMore={loadMore} />
      </If>
    </SidePanel>
  );

  return (
    <WorkbenchPage
      panel={!props.narrow && hasMap() ? panel() : null}
      footer={props.narrow && hasMap() ? panel() : null}
      bar={
        <View class={`h-12 flex-row items-center border-b border-border ${props.narrow ? "gap-1 px-2" : "gap-3 px-4"}`}>
          <Heading level={1}>{t("shell.nav.map")}</Heading>
          <If when={located() > 0}>
            <Text class="text-sm tabular-nums text-fg-muted">{located()}</Text>
          </If>
          <View class="flex-1" />
          <ScopeSelect />
          <IconButton disabled={!ready() || empty()} size="sm" label={t("collections.places.zoomIn")} icon={<Icon name="lucide/plus" />} onPress={() => map?.zoomBy(1)} />
          <IconButton disabled={!ready() || empty()} size="sm" label={t("collections.places.zoomOut")} icon={<Icon name="lucide/minus" />} onPress={() => map?.zoomBy(-1)} />
        </View>
      }
    >
      <If when={failure()}>
        <View class="border-b border-border px-4 py-2">
          <Alert tone="warning" action={<Button size="sm" label={t("common.retry")} onPress={clusters.refetch} />}>
            {failure()}
          </Alert>
        </View>
      </If>
      <If when={loading()}>
        <View class="p-6">
          <Spinner label={t("common.loading")} />
        </View>
      </If>
      <If when={empty()}>
        <View class="px-6">
          <EmptyState icon="places" part="explore" title={t("collections.places.emptyTitle")} sentence={t("collections.places.emptySentence")} />
        </View>
      </If>
      <If when={hasMap()}>
        <MapView
          testID="places-map"
          class="flex-1"
          ref={(node) => (map = node)}
          photos={photos()}
          view={view}
          center={untracked(center)}
          selectable
          selection={selection()}
          onReady={() => ready.set(true)}
          onViewport={(next) => void showPhotos(next)}
          onSelect={select}
          onOpen={(id) => props.navigate(`/assets/${id}`)}
          onError={(message) => problem.set(message)}
        />
      </If>
    </WorkbenchPage>
  );
}
