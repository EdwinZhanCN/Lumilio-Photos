// The map port (plan D10): web/'s MapComponent as the `lumilio.map` native
// component. On the web the host draws it in the page with Leaflet
// (host/src/map.js, loaded from `lib` with the first map); never a WebView,
// whose sandboxed frame sends no Referer and gets OpenStreetMap's "Access
// blocked" tiles. Headless `nsh test` keeps the props and takes events
// (`app.nativeProps`, `app.nativeEvent` on the view's `testID`). A native
// target registers the same name from the app's crate; until one does, the
// view stays empty there.
import { colorScheme, nativeComponent, token, type NativeComponentRef } from "nsh";
import { t } from "nsh/i18n";
import lib from "../../assets/map/lumilio-map.js?url";
import { tn } from "../lib/i18n";
import { region } from "../lib/preferences";

/** A photograph on the map, in WGS-84 (as the Server stores it). */
export type MapPhoto = { id: string; lat: number; lng: number; title: string; thumb: string };
/** Where the map looks: its box, centre and zoom, in WGS-84. */
export type MapViewport = { west: number; south: number; east: number; north: number; lat: number; lng: number; zoom: number };
/** A picked marker (web/'s MapSelection): its photographs' box and the marker's position. */
export type MapSelection = { ids: string[]; south: number; west: number; north: number; east: number; lat: number; lng: number };
export type MapBox = { south: number; west: number; north: number; east: number };

type Palette = Record<"bg" | "bgRaised" | "bgSunken" | "border" | "borderStrong" | "fg" | "fgMuted" | "fgSubtle" | "fgFaint" | "accent", string>;
type HostProps = {
  lib: string;
  photos: MapPhoto[];
  view?: { lat: number; lng: number; zoom: number } | null;
  center?: { lat: number; lng: number; zoom: number } | null;
  single?: boolean;
  selectable?: boolean;
  selection?: { ids: string[]; lat: number; lng: number } | null;
  bounds?: MapBox | null;
  region: "china" | "other";
  dark: boolean;
  palette: Palette;
  labels: { one: string; other: string };
  zoomControl?: boolean;
  rounded?: boolean;
};
type HostEvents = {
  ready: { region: string };
  viewport: MapViewport;
  select: MapSelection | null;
  open: { id: string };
  error: { message: string };
};

const HostMap = nativeComponent<HostProps, HostEvents>("lumilio.map", {
  props: ["lib", "photos", "view", "center", "single", "selectable", "selection", "bounds", "region", "dark", "palette", "labels", "zoomControl", "rounded"],
  events: ["ready", "viewport", "select", "open", "error"],
});

/** The map's commands, through its ref. */
export type MapRef = {
  zoomBy(delta: number): void;
  fitBounds(box: MapBox): void;
  setView(lat: number, lng: number, zoom?: number): void;
};

/**
 * web/'s MapComponent. `photos` are clustered unless `single`; with
 * `selectable` a marker reports `onSelect` (a press on the bare map clears
 * it) instead of zooming in or `onOpen`. `view` is where it starts; without
 * one it fits the first photographs. `bounds` draws a box (the filter's).
 */
export function MapView(props: {
  photos: MapPhoto[];
  view?: { lat: number; lng: number; zoom: number } | null;
  center?: { lat: number; lng: number; zoom: number } | null;
  single?: boolean;
  selectable?: boolean;
  selection?: MapSelection | null;
  bounds?: MapBox | null;
  zoomControl?: boolean;
  rounded?: boolean;
  testID?: string;
  class?: string;
  accessibilityLabel?: string;
  ref?: (map: MapRef | null) => void;
  onReady?: () => void;
  onViewport?: (viewport: MapViewport) => void;
  onSelect?: (selection: MapSelection | null) => void;
  onOpen?: (id: string) => void;
  onError?: (message: string) => void;
}) {
  const palette = (): Palette => ({
    bg: token("bg"),
    bgRaised: token("bg-raised"),
    bgSunken: token("bg-sunken"),
    border: token("border"),
    borderStrong: token("border-strong"),
    fg: token("fg"),
    fgMuted: token("fg-muted"),
    fgSubtle: token("fg-subtle"),
    fgFaint: token("fg-faint"),
    accent: token("accent"),
  });
  return (
    <HostMap
      ref={(node: NativeComponentRef) =>
        props.ref?.(
          node && {
            zoomBy: (delta) => node.command("zoomBy", { delta }),
            fitBounds: (box) => node.command("fitBounds", box),
            setView: (lat, lng, zoom) => node.command("setView", { lat, lng, zoom }),
          },
        )
      }
      testID={props.testID}
      class={props.class}
      accessibilityLabel={props.accessibilityLabel}
      lib={lib}
      photos={props.photos}
      view={props.view ?? null}
      center={props.center ?? null}
      single={props.single ?? false}
      selectable={props.selectable ?? false}
      selection={props.selection ? { ids: props.selection.ids, lat: props.selection.lat, lng: props.selection.lng } : null}
      bounds={props.bounds ?? null}
      region={region()}
      dark={colorScheme() === "dark"}
      palette={palette()}
      labels={{ one: tn("assets.map.markerLabel", 1), other: t("assets.map.markerLabel.other", { count: "{count}" }) }}
      zoomControl={props.zoomControl ?? false}
      rounded={props.rounded ?? false}
      onReady={() => props.onReady?.()}
      onViewport={(viewport) => props.onViewport?.(viewport)}
      onSelect={(selection) => props.onSelect?.(selection)}
      onOpen={({ id }) => props.onOpen?.(id)}
      onError={({ message }) => props.onError?.(message)}
    />
  );
}
