import { MapContainer, Marker, Rectangle, TileLayer, useMap, useMapEvents } from "react-leaflet";
import "leaflet/dist/leaflet.css";
import L, { type LatLngTuple } from "leaflet";
import Supercluster, { type BBox, type ClusterFeature, type PointFeature } from "supercluster";
import type { MapComponentProps, MapSelection, MapViewport, PhotoLocation } from "./types";
import {
  autoConvertCoordinates,
  convertFromGaodeCoordinates,
} from "@/lib/geo/coordinateConversion";
import { useI18n } from "@/lib/i18n.tsx";
import { usePreference } from "@/lib/preferences/preferences";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { assetUrls } from "@/lib/assets/assetUrls";

type ClusterPointProperties = {
  locationId: string;
};

type ClusterProperties = {
  cluster: true;
  cluster_id: number;
  point_count: number;
  point_count_abbreviated: number | string;
};

type ClusterPoint = PointFeature<ClusterPointProperties>;
type MapCluster = ClusterFeature<Record<string, never>>;
type ClusterResult = ClusterPoint | MapCluster;

const isClusterResult = (feature: ClusterResult): feature is MapCluster => {
  const properties = feature.properties as Partial<ClusterProperties>;
  return properties.cluster === true && typeof properties.cluster_id === "number";
};

const isSameBBox = (left: BBox, right: BBox): boolean =>
  left.every((value, index) => Math.abs(value - right[index]) < 1e-6);

const escapeHtml = (value: string): string =>
  value.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");

type MarkerIconOptions = {
  thumbnailUrl?: string;
  /** Drawn in the badge; omitted for a single photograph. */
  count?: number;
  /** Visually hidden text that names the marker for keyboard and screen reader users. */
  label: string;
  selected: boolean;
  size: number;
};

/**
 * A marker is the person's own photograph: a small square thumbnail with a
 * 4 px radius and a 2 px page-coloured border, a neutral count badge for a
 * cluster, and the accent ring when selected. Styles live in the component's
 * scoped CSS so they follow the theme tokens.
 */
const createMarkerIcon = ({ thumbnailUrl, count, label, selected, size }: MarkerIconOptions) =>
  L.divIcon({
    html: `<div class="lm-marker${selected ? " lm-marker-selected" : ""}" style="width:${size}px;height:${size}px">
      <div class="lm-marker-image">${
        thumbnailUrl ? `<img src="${escapeHtml(thumbnailUrl)}" alt="" draggable="false" />` : ""
      }</div>
      ${count !== undefined ? `<span class="lm-marker-count" aria-hidden="true">${count.toLocaleString()}</span>` : ""}
      <span class="lm-sr">${escapeHtml(label)}</span>
    </div>`,
    className: "lm-marker-container",
    iconSize: [size, size],
    iconAnchor: [size / 2, size / 2],
  });

// Map tile layer configurations
const mapConfigs = {
  china: {
    url: "https://webrd0{s}.is.autonavi.com/appmaptile?lang=zh_cn&size=1&scale=1&style=8&x={x}&y={y}&z={z}",
    attribution: '&copy; <a href="https://ditu.amap.com/">高德地图</a>',
    subdomains: ["1", "2", "3", "4"],
    maxZoom: 18,
  },
  other: {
    url: "https://{s}.tile.openstreetmap.org/{z}/{x}/{y}.png",
    attribution:
      '&copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a> contributors',
    subdomains: ["a", "b", "c"],
    maxZoom: 19,
  },
};

interface MapViewportWatcherProps {
  onViewportChange: (viewport: MapViewport) => void;
}

function MapViewportWatcher({ onViewportChange }: MapViewportWatcherProps) {
  const map = useMap();

  const emitViewport = useCallback(() => {
    const bounds = map.getBounds();
    onViewportChange({
      bbox: [bounds.getWest(), bounds.getSouth(), bounds.getEast(), bounds.getNorth()],
      zoom: map.getZoom(),
    });
  }, [map, onViewportChange]);

  useEffect(() => {
    emitViewport();

    map.on("moveend", emitViewport);
    map.on("zoomend", emitViewport);
    map.on("resize", emitViewport);

    return () => {
      map.off("moveend", emitViewport);
      map.off("zoomend", emitViewport);
      map.off("resize", emitViewport);
    };
  }, [emitViewport, map]);

  return null;
}

interface MapAutoFitBoundsProps {
  bounds: L.LatLngBounds | null;
  enabled: boolean;
  fitKey: number;
}

function MapAutoFitBounds({ bounds, enabled, fitKey }: MapAutoFitBoundsProps) {
  const map = useMap();
  const hasFittedRef = useRef(false);

  useEffect(() => {
    hasFittedRef.current = false;
  }, [fitKey]);

  useEffect(() => {
    if (!enabled || !bounds || hasFittedRef.current) {
      return;
    }

    map.fitBounds(bounds, { padding: [20, 20] });
    hasFittedRef.current = true;
  }, [bounds, enabled, map]);

  return null;
}

type ClusterIndex = Supercluster<ClusterPointProperties, Record<string, never>>;

/** True when a marker sits where the selected marker sat, within a few pixels. */
function isSelectedPosition(
  map: L.Map,
  selection: MapSelection | null | undefined,
  position: LatLngTuple,
  assetCount: number,
): boolean {
  if (!selection || selection.assetIds.length !== assetCount) return false;
  const selected = map.latLngToContainerPoint(selection.position);
  const candidate = map.latLngToContainerPoint(position);
  return selected.distanceTo(candidate) < 8;
}

interface ClusterMarkerProps {
  cluster: MapCluster;
  clusterIndex: ClusterIndex;
  locationById: Map<string, PhotoLocation>;
  selection?: MapSelection | null;
  label: (count: number) => string;
  maxZoom: number;
  /** Without a selection handler a cluster zooms into itself. */
  onSelect?: (selection: MapSelection) => void;
}

function ClusterMarker({
  cluster,
  clusterIndex,
  locationById,
  selection,
  label,
  maxZoom,
  onSelect,
}: ClusterMarkerProps) {
  const map = useMap();
  const [lng, lat] = cluster.geometry.coordinates;
  const count = cluster.properties.point_count;
  const clusterId = cluster.properties.cluster_id;
  const selected = isSelectedPosition(map, selection, [lat, lng], count);

  const thumbnailUrl = useMemo(() => {
    const leaf = clusterIndex.getLeaves(clusterId, 1)[0];
    return leaf ? locationById.get(leaf.properties.locationId)?.thumbnailUrl : undefined;
  }, [clusterId, clusterIndex, locationById]);

  const text = label(count);
  const icon = useMemo(
    () =>
      createMarkerIcon({
        thumbnailUrl,
        count,
        label: text,
        selected,
        size: count < 100 ? 44 : 52,
      }),
    [count, selected, text, thumbnailUrl],
  );

  return (
    <Marker
      position={[lat, lng]}
      icon={icon}
      eventHandlers={{
        click: () => {
          if (!onSelect) {
            const expansionZoom = Math.min(
              clusterIndex.getClusterExpansionZoom(clusterId),
              maxZoom,
            );
            map.flyTo([lat, lng], expansionZoom, { duration: 0.35 });
            return;
          }
          const ids = clusterIndex
            .getLeaves(clusterId, Infinity)
            .map((leaf) => leaf.properties.locationId);
          onSelect(buildSelection(ids, locationById, [lat, lng]));
        },
      }}
    />
  );
}

interface PhotoMarkerProps {
  location: PhotoLocation;
  selection?: MapSelection | null;
  size: number;
  label: (count: number) => string;
  onActivate: (location: PhotoLocation) => void;
}

function PhotoMarker({ location, selection, size, label, onActivate }: PhotoMarkerProps) {
  const map = useMap();
  const position = location.position as LatLngTuple;
  const selected = isSelectedPosition(map, selection, position, 1);
  const thumbnailUrl =
    location.thumbnailUrl ??
    (location.asset?.asset_id
      ? assetUrls.getThumbnailUrl(location.asset.asset_id, "small")
      : undefined);
  const text = location.title || label(1);
  const icon = useMemo(
    () => createMarkerIcon({ thumbnailUrl, label: text, selected, size }),
    [selected, size, text, thumbnailUrl],
  );

  return (
    <Marker position={position} icon={icon} eventHandlers={{ click: () => onActivate(location) }} />
  );
}

function buildSelection(
  ids: string[],
  locationById: Map<string, PhotoLocation>,
  position: LatLngTuple,
): MapSelection {
  let south = Infinity;
  let north = -Infinity;
  let west = Infinity;
  let east = -Infinity;
  ids.forEach((id) => {
    const location = locationById.get(id);
    if (!location) return;
    const [lat, lng] = location.position as LatLngTuple;
    south = Math.min(south, lat);
    north = Math.max(north, lat);
    west = Math.min(west, lng);
    east = Math.max(east, lng);
  });
  return {
    assetIds: ids,
    position,
    bounds: [
      [south, west],
      [north, east],
    ],
    center: [(south + north) / 2, (west + east) / 2],
  };
}

/** A click on the bare map clears the selection. */
function MapClickClear({ onClear }: { onClear: () => void }) {
  useMapEvents({ click: onClear });
  return null;
}

/** Hands the Leaflet map to the page so its bar can zoom and fit it. */
/**
 * Leaflet finishes a zoom animation from a timer. If the map is removed while
 * one is running, that timer still fires and reads panes that no longer exist.
 * Clearing the flag it checks before removal makes the late timer a no-op.
 */
function SettleBeforeUnmount() {
  const map = useMap();
  useEffect(
    () => () => {
      (map as unknown as { _animatingZoom?: boolean })._animatingZoom = false;
    },
    [map],
  );
  return null;
}

function MapReady({ onMapReady }: { onMapReady: (map: L.Map | null) => void }) {
  const map = useMap();
  useEffect(() => {
    onMapReady(map);
    return () => onMapReady(null);
  }, [map, onMapReady]);
  return null;
}

/**
 * The map is drawn to the page's tokens: a muted tile layer (a CSS filter on
 * the tile pane only, so markers keep their own pictures), neutral control
 * chrome, and photograph markers. Popups never open over the map.
 */
const mapStyles = `
  .lm-map .leaflet-container {
    background: var(--lm-bg-sunken);
    font-family: inherit;
    outline: none;
  }
  .lm-map .leaflet-tile-pane {
    filter: grayscale(0.85) contrast(0.95);
  }
  [data-theme="dark"] .lm-map .leaflet-tile-pane {
    filter: invert(1) grayscale(1) brightness(0.72) contrast(0.9);
  }
  .lm-map .leaflet-bar {
    border: 1px solid var(--lm-border-strong);
    border-radius: 6px;
    box-shadow: none;
    overflow: hidden;
  }
  .lm-map .leaflet-bar a {
    background: var(--lm-bg-raised);
    border-bottom: 1px solid var(--lm-border);
    color: var(--lm-fg);
    width: 28px;
    height: 28px;
    line-height: 28px;
  }
  .lm-map .leaflet-bar a:last-child { border-bottom: 0; }
  .lm-map .leaflet-bar a:hover { background: var(--lm-bg-sunken); color: var(--lm-fg); }
  .lm-map .leaflet-bar a.leaflet-disabled { color: var(--lm-fg-faint); background: var(--lm-bg-raised); }
  .lm-map .leaflet-control-attribution {
    background: color-mix(in oklch, var(--lm-bg) 88%, transparent);
    color: var(--lm-fg-subtle);
    font-size: 11px;
    line-height: 16px;
    padding: 0 6px;
  }
  .lm-map .leaflet-control-attribution a { color: var(--lm-fg-muted); }
  .lm-map .leaflet-bounds { stroke: var(--lm-accent); stroke-width: 1.5; fill: var(--lm-accent); fill-opacity: 0.08; }
  .lm-map .lm-marker-container { background: none; border: 0; }
  .lm-map .lm-marker { position: relative; cursor: pointer; }
  .lm-map .lm-marker-image {
    width: 100%;
    height: 100%;
    overflow: hidden;
    box-sizing: border-box;
    border: 2px solid var(--lm-bg);
    border-radius: 4px;
    background: var(--lm-bg-sunken);
    outline: 1px solid var(--lm-border-strong);
  }
  .lm-map .lm-marker-image img { display: block; width: 100%; height: 100%; object-fit: cover; }
  .lm-map .lm-marker-selected .lm-marker-image,
  .lm-map .leaflet-marker-icon:focus-visible .lm-marker-image {
    outline: 2px solid var(--lm-accent);
    outline-offset: 1px;
  }
  .lm-map .leaflet-marker-icon:focus-visible { outline: none; }
  .lm-map .lm-marker-count {
    position: absolute;
    top: -6px;
    right: -6px;
    min-width: 20px;
    height: 20px;
    padding: 0 4px;
    box-sizing: border-box;
    border: 1px solid var(--lm-border-strong);
    border-radius: 4px;
    background: var(--lm-bg-raised);
    color: var(--lm-fg);
    font-size: 11px;
    font-weight: 500;
    line-height: 18px;
    text-align: center;
    font-variant-numeric: tabular-nums;
  }
  .lm-map .lm-sr {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
`;

function MapComponent({
  photoLocations = [],
  onPointClick,
  center,
  zoom = 10,
  height = "400px",
  className = "",
  rounded = true,
  showSinglePhoto = false,
  boundsOverlay,
  onViewportChange,
  selection,
  onSelect,
  zoomControl = true,
  onMapReady,
}: MapComponentProps) {
  const [region] = usePreference("region");
  const { t } = useI18n();
  const [mapKey, setMapKey] = useState(0);
  const [viewport, setViewport] = useState<MapViewport | null>(null);

  // Determine which map provider to use based on region setting
  const mapConfig = mapConfigs[region];
  const isChina = region === "china";

  const markerLabel = useCallback(
    (count: number) => t("assets.map.markerLabel", { count, defaultValue: "{{count}} assets" }),
    [t],
  );

  // Convert photo locations coordinates for the appropriate map system
  const convertedPhotoLocations = useMemo(
    () =>
      photoLocations.map((location) => {
        const position = location.position as [number, number];
        const converted = autoConvertCoordinates(
          position[1], // longitude
          position[0], // latitude
          isChina,
        );
        return {
          ...location,
          position: [converted.latitude, converted.longitude] as LatLngTuple,
        };
      }),
    [isChina, photoLocations],
  );

  // Default center based on region with coordinate conversion
  const getDefaultCenter = useCallback((): LatLngTuple => {
    if (center) {
      const converted = autoConvertCoordinates(center[1], center[0], isChina);
      return [converted.latitude, converted.longitude];
    }
    return isChina ? [39.9042, 116.4074] : [51.505, -0.09]; // Beijing or London
  }, [center, isChina]);

  // Force map re-render when region changes
  useEffect(() => {
    setMapKey((prev) => prev + 1);
    setViewport(null);
  }, [region]);

  const initialCenter = useMemo((): LatLngTuple => {
    if (convertedPhotoLocations.length === 1) {
      return convertedPhotoLocations[0].position as LatLngTuple;
    }
    if (boundsOverlay) {
      const centerLat = (boundsOverlay.north + boundsOverlay.south) / 2;
      const centerLng = (boundsOverlay.east + boundsOverlay.west) / 2;
      const converted = autoConvertCoordinates(centerLng, centerLat, isChina);
      return [converted.latitude, converted.longitude];
    }
    return getDefaultCenter();
  }, [boundsOverlay, convertedPhotoLocations, getDefaultCenter, isChina]);

  const initialZoom = showSinglePhoto ? 15 : zoom;

  const overlayBounds = useMemo(() => {
    if (!boundsOverlay) {
      return null;
    }

    const southWest = autoConvertCoordinates(boundsOverlay.west, boundsOverlay.south, isChina);
    const northEast = autoConvertCoordinates(boundsOverlay.east, boundsOverlay.north, isChina);

    return L.latLngBounds(
      [southWest.latitude, southWest.longitude],
      [northEast.latitude, northEast.longitude],
    );
  }, [boundsOverlay, isChina]);

  const fitBounds = useMemo(() => {
    if (showSinglePhoto || convertedPhotoLocations.length <= 1) {
      return overlayBounds;
    }

    return L.latLngBounds(
      convertedPhotoLocations.map((location) => location.position as LatLngTuple),
    );
  }, [convertedPhotoLocations, overlayBounds, showSinglePhoto]);

  const locationById = useMemo(() => {
    const lookup = new Map<string, PhotoLocation>();
    convertedPhotoLocations.forEach((location) => {
      lookup.set(location.id, location);
    });
    return lookup;
  }, [convertedPhotoLocations]);

  const originalById = useMemo(() => {
    const lookup = new Map<string, PhotoLocation>();
    photoLocations.forEach((location) => {
      lookup.set(location.id, location);
    });
    return lookup;
  }, [photoLocations]);

  const points = useMemo<ClusterPoint[]>(
    () =>
      convertedPhotoLocations.map((location) => {
        const [lat, lng] = location.position as LatLngTuple;
        return {
          type: "Feature",
          geometry: {
            type: "Point",
            coordinates: [lng, lat],
          },
          properties: {
            locationId: location.id,
          },
        };
      }),
    [convertedPhotoLocations],
  );

  const clusterIndex = useMemo(() => {
    const index = new Supercluster<ClusterPointProperties, Record<string, never>>({
      radius: 64,
      minPoints: 2,
      minZoom: 0,
      maxZoom: Math.max(0, mapConfig.maxZoom - 1),
    });
    index.load(points);
    return index;
  }, [mapConfig.maxZoom, points]);

  const defaultBbox = useMemo<BBox>(() => {
    if (fitBounds) {
      return [fitBounds.getWest(), fitBounds.getSouth(), fitBounds.getEast(), fitBounds.getNorth()];
    }

    const [lat, lng] = initialCenter;
    return [lng - 0.2, lat - 0.2, lng + 0.2, lat + 0.2];
  }, [fitBounds, initialCenter]);

  const handleViewportChange = useCallback(
    (nextViewport: MapViewport) => {
      setViewport((currentViewport) => {
        if (
          currentViewport &&
          currentViewport.zoom === nextViewport.zoom &&
          isSameBBox(currentViewport.bbox, nextViewport.bbox)
        ) {
          return currentViewport;
        }
        return nextViewport;
      });

      if (!onViewportChange) return;
      if (!isChina) {
        onViewportChange(nextViewport);
        return;
      }
      const [west, south, east, north] = nextViewport.bbox;
      const southWest = convertFromGaodeCoordinates(west, south);
      const northEast = convertFromGaodeCoordinates(east, north);
      onViewportChange({
        zoom: nextViewport.zoom,
        bbox: [southWest.longitude, southWest.latitude, northEast.longitude, northEast.latitude],
      });
    },
    [isChina, onViewportChange],
  );

  const visibleFeatures = useMemo(() => {
    if (showSinglePhoto || points.length === 0) {
      return [] as ClusterResult[];
    }

    const bbox = viewport?.bbox ?? defaultBbox;
    const zoomLevel = Math.floor(viewport?.zoom ?? initialZoom);
    return clusterIndex.getClusters(bbox, zoomLevel);
  }, [
    clusterIndex,
    defaultBbox,
    initialZoom,
    points.length,
    showSinglePhoto,
    viewport?.bbox,
    viewport?.zoom,
  ]);

  // Selecting reports the selection in map coordinates; the centre is
  // reported in the coordinates stored with the assets.
  const select = useCallback(
    (next: MapSelection) => {
      if (!onSelect) return;
      const originals = next.assetIds
        .map((id) => originalById.get(id)?.position as LatLngTuple | undefined)
        .filter((position): position is LatLngTuple => Boolean(position));
      const south = Math.min(...originals.map((p) => p[0]));
      const north = Math.max(...originals.map((p) => p[0]));
      const west = Math.min(...originals.map((p) => p[1]));
      const east = Math.max(...originals.map((p) => p[1]));
      onSelect({
        ...next,
        center: originals.length > 0 ? [(south + north) / 2, (west + east) / 2] : next.center,
      });
    },
    [onSelect, originalById],
  );

  const activatePhoto = useCallback(
    (location: PhotoLocation) => {
      if (onSelect) {
        select(buildSelection([location.id], locationById, location.position as LatLngTuple));
        return;
      }
      onPointClick?.(location.id);
    },
    [locationById, onPointClick, onSelect, select],
  );

  const clearSelection = useCallback(() => {
    if (selection) onSelect?.(null);
  }, [onSelect, selection]);

  return (
    <div className={`map-container lm-map ${className}`} style={{ height }}>
      <style>{`${mapStyles}
        .lm-map .leaflet-container { border-radius: ${rounded ? "6px" : "0"}; }`}</style>

      <MapContainer
        key={mapKey}
        center={initialCenter}
        zoom={initialZoom}
        style={{ height: "100%", width: "100%" }}
        zoomControl={zoomControl}
        scrollWheelZoom={true}
      >
        <TileLayer
          attribution={mapConfig.attribution}
          url={mapConfig.url}
          subdomains={mapConfig.subdomains}
          maxZoom={mapConfig.maxZoom}
        />

        <MapViewportWatcher onViewportChange={handleViewportChange} />
        <MapAutoFitBounds bounds={fitBounds} enabled={!showSinglePhoto} fitKey={mapKey} />
        <SettleBeforeUnmount />
        {onMapReady ? <MapReady onMapReady={onMapReady} /> : null}
        {onSelect ? <MapClickClear onClear={clearSelection} /> : null}

        {overlayBounds && (
          <Rectangle bounds={overlayBounds} pathOptions={{ className: "leaflet-bounds" }} />
        )}

        {showSinglePhoto
          ? convertedPhotoLocations.map((location) => (
              <PhotoMarker
                key={location.id}
                location={location}
                selection={selection}
                size={48}
                label={markerLabel}
                onActivate={activatePhoto}
              />
            ))
          : visibleFeatures.map((feature) => {
              if (isClusterResult(feature)) {
                return (
                  <ClusterMarker
                    key={`cluster-${feature.properties.cluster_id}`}
                    cluster={feature}
                    clusterIndex={clusterIndex}
                    locationById={locationById}
                    selection={selection}
                    label={markerLabel}
                    maxZoom={mapConfig.maxZoom}
                    onSelect={onSelect ? select : undefined}
                  />
                );
              }

              const location = locationById.get(feature.properties.locationId);
              if (!location) {
                return null;
              }

              return (
                <PhotoMarker
                  key={location.id}
                  location={location}
                  selection={selection}
                  size={40}
                  label={markerLabel}
                  onActivate={activatePhoto}
                />
              );
            })}
      </MapContainer>
    </div>
  );
}

export default MapComponent;
