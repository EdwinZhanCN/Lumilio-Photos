import { MapContainer, Marker, Rectangle, TileLayer, useMap, useMapEvents } from "react-leaflet";
import "leaflet/dist/leaflet.css";
import L, { DivIcon, LatLngTuple } from "leaflet";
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
  value
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");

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
      ${count !== undefined ? `<span class="lm-marker-count">${count.toLocaleString()}</span>` : ""}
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

interface ClusterMarkerProps {
  cluster: MapCluster;
  clusterIndex: Supercluster<ClusterPointProperties, Record<string, never>>;
  maxZoom: number;
}

function ClusterMarker({ cluster, clusterIndex, maxZoom }: ClusterMarkerProps) {
  const map = useMap();
  const [lng, lat] = cluster.geometry.coordinates;
  const count = cluster.properties.point_count;
  const clusterId = cluster.properties.cluster_id;

  return (
    <Marker
      position={[lat, lng]}
      icon={createClusterMarkerIcon(count)}
      eventHandlers={{
        click: () => {
          const expansionZoom = Math.min(clusterIndex.getClusterExpansionZoom(clusterId), maxZoom);
          map.flyTo([lat, lng], expansionZoom, { duration: 0.35 });
        },
      }}
    />
  );
}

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
}: MapComponentProps) {
  const [region] = usePreference("region");
  const { t } = useI18n();
  const [mapKey, setMapKey] = useState(0);
  const [viewport, setViewport] = useState<MapViewport | null>(null);

  // Determine which map provider to use based on region setting
  const mapConfig = mapConfigs[region];
  const isChina = region === "china";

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

  const renderPopup = (location: PhotoLocation) => {
    const thumbnailUrl = location.asset?.asset_id
      ? assetUrls.getThumbnailUrl(location.asset.asset_id, "small")
      : undefined;

    return (
      <Popup closeButton={false} autoPan={false} className="photo-preview-popup">
        <div className="photo-popup">
          {(location.thumbnailUrl || thumbnailUrl) && (
            <img
              src={location.thumbnailUrl || thumbnailUrl}
              alt={location.title}
              className="photo-popup-image"
              onError={(e) => {
                const target = e.target as HTMLImageElement;
                target.style.display = "none";
              }}
            />
          )}
          <div className="photo-popup-body">
            <div className="photo-popup-kicker">Preview</div>
            <h3>{location.title}</h3>
            {location.description && <p>{location.description}</p>}
          </div>
          {location.asset && (
            <div className="photo-popup-meta">
              {location.asset.original_filename}
              {location.asset.upload_time && (
                <div>
                  {t("common.uploaded", {
                    defaultValue: "Uploaded",
                  })}
                  : {new Date(location.asset.upload_time).toLocaleDateString()}
                </div>
              )}
            </div>
          )}
        </div>
      </Popup>
    );
  };

  const createPhotoMarkerHandlers = useCallback(
    (locationId: string) => ({
      mouseover: (event: any) => {
        event.target.openPopup();
      },
      mouseout: (event: any) => {
        event.target.closePopup();
      },
      click: () => {
        onPointClick?.(locationId);
      },
    }),
    [onPointClick],
  );

  return (
    <div className={`map-container ${className}`} style={{ height }}>
      <style>{`
        .photo-marker-container .photo-marker:hover {
          transform: scale(1.1);
        }
        .photo-cluster-marker {
          border-radius: 999px;
          border: 3px solid #ffffff;
          background: radial-gradient(circle at 30% 30%, #38bdf8, #2563eb);
          box-shadow: 0 6px 14px rgba(0, 0, 0, 0.26);
          display: flex;
          align-items: center;
          justify-content: center;
          transition: transform 0.2s ease;
          color: #ffffff;
          font-weight: 700;
          font-size: 13px;
          line-height: 1;
          cursor: pointer;
        }
        .photo-cluster-marker:hover {
          transform: scale(1.08);
        }
        .photo-preview-popup .leaflet-popup-content-wrapper {
          border-radius: 18px;
          padding: 0;
          box-shadow: 0 22px 44px -24px rgba(15, 23, 42, 0.45);
          background: rgba(255, 255, 255, 0.94);
          backdrop-filter: blur(18px);
        }
        .photo-preview-popup .leaflet-popup-tip {
          background: rgba(255, 255, 255, 0.94);
          box-shadow: none;
        }
        .leaflet-container {
          border-radius: ${rounded ? "8px" : "0"};
        }
        .leaflet-popup-content {
          margin: 0;
          line-height: 1.4;
        }
        .photo-popup {
          overflow: hidden;
          min-width: 220px;
        }
        .photo-popup-body {
          padding: 12px 14px 10px;
        }
        .photo-popup-kicker {
          margin: 0 0 6px 0;
          color: rgba(71, 85, 105, 0.9);
          font-size: 10px;
          font-weight: 700;
          letter-spacing: 0.16em;
          text-transform: uppercase;
        }
        .leaflet-popup-content h3 {
          margin: 0 0 6px 0;
          font-size: 16px;
          font-weight: 600;
          color: #0f172a;
        }
        .leaflet-popup-content p {
          margin: 0;
          color: #475569;
          font-size: 13px;
        }
        .photo-popup-image {
          display: block;
          width: 100%;
          height: 132px;
          object-fit: cover;
          margin: 0;
        }
        .photo-popup-meta {
          border-top: 1px solid rgba(148, 163, 184, 0.18);
          padding: 10px 14px 12px;
          color: #64748b;
          font-size: 11px;
          line-height: 1.45;
        }
      `}</style>

      <MapContainer
        key={mapKey}
        center={initialCenter}
        zoom={initialZoom}
        style={{ height: "100%", width: "100%" }}
        zoomControl={true}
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

        {overlayBounds && (
          <Rectangle
            bounds={overlayBounds}
            pathOptions={{
              color: "#2563eb",
              fillColor: "#38bdf8",
              fillOpacity: 0.18,
              weight: 2,
            }}
          />
        )}

        {showSinglePhoto
          ? convertedPhotoLocations.map((location) => {
              const thumbnailUrl = location.asset?.asset_id
                ? assetUrls.getThumbnailUrl(location.asset.asset_id, "small")
                : undefined;

              return (
                <Marker
                  key={location.id}
                  position={location.position}
                  icon={createPhotoMarkerIcon(location.thumbnailUrl || thumbnailUrl, 50)}
                  eventHandlers={createPhotoMarkerHandlers(location.id)}
                >
                  {renderPopup(location)}
                </Marker>
              );
            })
          : visibleFeatures.map((feature) => {
              if (isClusterResult(feature)) {
                return (
                  <ClusterMarker
                    key={`cluster-${feature.properties.cluster_id}`}
                    cluster={feature}
                    clusterIndex={clusterIndex}
                    maxZoom={mapConfig.maxZoom}
                  />
                );
              }

              const location = locationById.get(feature.properties.locationId);
              if (!location) {
                return null;
              }

              const thumbnailUrl = location.asset?.asset_id
                ? assetUrls.getThumbnailUrl(location.asset.asset_id, "small")
                : undefined;

              return (
                <Marker
                  key={location.id}
                  position={location.position}
                  icon={createPhotoMarkerIcon(location.thumbnailUrl || thumbnailUrl, 40)}
                  eventHandlers={createPhotoMarkerHandlers(location.id)}
                >
                  {renderPopup(location)}
                </Marker>
              );
            })}
      </MapContainer>
    </div>
  );
}

export default MapComponent;
