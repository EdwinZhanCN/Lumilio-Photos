import type { LatLngExpression, LatLngTuple, Map as LeafletMap } from "leaflet";
import type { BBox } from "supercluster";

import type { Asset } from "@/lib/assets/types";

export type PhotoLocation = {
  id: string;
  position: LatLngExpression;
  title: string;
  description?: string;
  thumbnailUrl?: string;
  asset?: Asset;
};

export type MapBoundsOverlay = {
  north: number;
  south: number;
  east: number;
  west: number;
};

export type MapViewport = {
  bbox: BBox;
  zoom: number;
};

/**
 * What the person picked on the map: one photograph or one cluster of them.
 * Positions are in the coordinates the map draws in; `center` is in the
 * coordinates stored with the assets.
 */
export type MapSelection = {
  assetIds: string[];
  position: LatLngTuple;
  bounds: [LatLngTuple, LatLngTuple];
  center: [number, number];
};

export interface MapComponentProps {
  photoLocations?: PhotoLocation[];
  onPointClick?: (assetId: string) => void;
  center?: LatLngTuple;
  zoom?: number;
  height?: string | number;
  className?: string;
  rounded?: boolean;
  showSinglePhoto?: boolean;
  boundsOverlay?: MapBoundsOverlay;
  onViewportChange?: (viewport: MapViewport) => void;
  /** The selected marker, drawn with the accent ring. */
  selection?: MapSelection | null;
  /** Called with a marker's selection, or `null` when the bare map is clicked. Without it a cluster zooms in and a photograph calls `onPointClick`. */
  onSelect?: (selection: MapSelection | null) => void;
  /** Leaflet's own zoom buttons; a page that docks its own turns them off. */
  zoomControl?: boolean;
  /** Receives the Leaflet map once it exists and `null` when it goes away. */
  onMapReady?: (map: LeafletMap | null) => void;
}
