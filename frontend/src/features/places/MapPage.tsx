// web/'s Map (first slice), on S10's design: Leaflet and Supercluster in an
// inline-html WebView (scripts/gen-map-html.mjs), OSM tiles as web/ shows
// them. web/'s photo markers: after each move the map reports its viewport,
// the page reads that box's located photos (/assets/map-points) and hands
// them over; the map clusters them as thumbnails with a count, a cluster
// pressed zooms in, a photo pressed opens it. The viewport is kept in the URL
// (lat, lng, zoom, as web/'s), which also opens the map there; otherwise it
// fits the location clusters (GPS groups, /locations/clusters, as web/'s: they
// need no geocoding, unlike the named places). Nothing located is the empty
// state.
import { signal, untracked, View, WebView } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Empty, Heading, Icon, IconButton, Spinner } from "lumilio-ui";
import { assetUrls, refreshMediaToken } from "../../lib/assets";
import { localizeAPIProblem } from "../../lib/problem";
import { api } from "../../lib/session";
import { MAP_HTML } from "./mapHtml";

type Viewport = { west: number; south: number; east: number; north: number; lat: number; lng: number; zoom: number };
const wrap = (lng: number) => {
  const wrapped = ((((lng + 180) % 360) + 360) % 360) - 180;
  return wrapped === -180 && lng > 0 ? 180 : wrapped;
};
/** web/'s normalizeViewportBBox: [-180, 180] longitudes (west > east across the antimeridian), clamped latitudes. */
export function normalizeBox(v: Pick<Viewport, "west" | "south" | "east" | "north">) {
  const south = Math.max(-90, Math.min(90, v.south));
  const north = Math.max(south, Math.min(90, v.north));
  if (v.east - v.west >= 360) return { west: -180, south, east: 180, north };
  return { west: wrap(v.west), south, east: wrap(v.east), north };
}
const number = (value: string | null, min: number, max: number) => {
  const n = value === null ? NaN : Number(value);
  return Number.isFinite(n) && n >= min && n <= max ? n : null;
};

export function MapPage(props: { path: string; navigate: (path: string, replace?: boolean) => void }) {
  const query = untracked(() => new URLSearchParams(props.path.split("?")[1] ?? ""));
  const lat = number(query.get("lat"), -90, 90);
  const lng = number(query.get("lng"), -180, 180);
  const zoom = number(query.get("zoom"), 1, 20);
  const view = lat !== null && lng !== null && zoom !== null ? { lat, lng, zoom } : null;
  let request = 0;
  async function showPhotos(v: Viewport) {
    const mine = ++request;
    props.navigate(`/collections/map?lat=${v.lat.toFixed(5)}&lng=${v.lng.toFixed(5)}&zoom=${v.zoom}`, true);
    await refreshMediaToken();
    const { data } = await api.GET("/api/v1/assets/map-points", { params: { query: { limit: 1000, ...normalizeBox(v) } } } as never).catch(() => ({ data: undefined }));
    if (mine !== request || !ref) return;
    const points = ((data as { points?: { asset_id: string; gps_latitude: number; gps_longitude: number; original_filename?: string }[] } | undefined)?.points ?? []).map((p) => ({
      id: p.asset_id,
      lat: p.gps_latitude,
      lng: p.gps_longitude,
      name: p.original_filename ?? "",
      thumb: assetUrls.thumbnail(p.asset_id, "small"),
    }));
    ref.injectJavaScript(`setPhotos(${JSON.stringify(points).replace(/</g, "\\u003c")})`);
  }
  type Cluster = { cluster_id: string; centroid_latitude: number; centroid_longitude: number; city?: string };
  const places = signal<Cluster[] | null>(null);
  const failure = signal("");
  type Ref = { injectJavaScript(script: string): void };
  let ref: Ref | null = null;
  const load = () =>
    void api.GET("/api/v1/locations/clusters", { params: { query: { limit: 500 } } } as never).then(
      ({ data, error }) => (data ? places.set(((data as { clusters?: Cluster[] }).clusters ?? []) as Cluster[]) : failure.set(localizeAPIProblem(error, t("collections.places.clustersError")))),
      (error) => failure.set(localizeAPIProblem(error, t("collections.places.clustersError"))),
    );
  load();
  const html = () =>
    MAP_HTML.replace("__VIEW__", JSON.stringify(view)).replace(
      "__POINTS__",
      // `<` escaped: names are data inside a <script>.
      JSON.stringify((places() ?? []).map((p) => ({ key: p.cluster_id, name: p.city ?? "", lat: p.centroid_latitude, lng: p.centroid_longitude }))).replace(/</g, "\\u003c"),
    );
  return (
    <View class="flex-1 gap-3">
      <View class="flex-row items-center gap-2">
        <View class="flex-1">
          <Heading level={1}>{t("shell.nav.map")}</Heading>
        </View>
        <IconButton size="sm" label={t("collections.places.zoomIn")} icon={<Icon name="lucide/plus" />} onPress={() => ref?.injectJavaScript("zoomBy(1)")} />
        <IconButton size="sm" label={t("collections.places.zoomOut")} icon={<Icon name="lucide/minus" />} onPress={() => ref?.injectJavaScript("zoomBy(-1)")} />
      </View>
      {failure() ? (
        <Alert tone="danger" action={<Button size="sm" label={t("common.retry")} onPress={load} />}>{failure()}</Alert>
      ) : places() === null ? (
        <Spinner label={t("common.loading")} />
      ) : places()!.length === 0 ? (
        <Empty icon="places" title={t("collections.places.emptyTitle")} />
      ) : (
        <View class="flex-1 overflow-hidden rounded-lg border border-border">
          <WebView
            testID="places-map"
            ref={(node: unknown) => (ref = node as Ref | null)}
            html={html()}
            style={{ flex: 1 }}
            onMessage={({ data }: { data: string }) => {
              const message = JSON.parse(data) as { asset?: string; viewport?: Viewport };
              if (message.viewport) void showPhotos(message.viewport);
              if (message.asset) props.navigate(`/assets/${message.asset}`);
            }}
          />
        </View>
      )}
    </View>
  );
}
