/**
 * # Places
 *
 * Places owns where photographs were taken: named places (with geocoding on), a
 * place's wall, and the Map of every located photo.
 *
 * ## State
 *
 * The Map is {@link MapView}: on the web the host draws Leaflet in the page
 * itself, never in a WebView, whose sandboxed frame sends no Referer and gets
 * OpenStreetMap's blocked tiles; a native client draws the tiles itself.
 * The page keeps the viewport in the URL and hands the map the viewport's
 * photos after each move; a marker selects its photos.
 *
 * The header counts photos across clusters in the selected scope. The
 * grid pages through the current bounds or a selected cluster. It moves
 * under the map on small screens. The map follows the theme's tokens and the
 * region preference (Gaode's tiles in GCJ-02 for china).
 *
 * ## Flows
 *
 * ```mermaid
 * flowchart LR
 *   PlacesPage --> PlacePage
 *   MapPage --> Photos["Viewport photos"]
 *   Photos --> viewer["Asset viewer"]
 * ```
 *
 * ## Data
 *
 * {@link listPlaces} reads `/locations/places`; the Map reads
 * `/locations/clusters` and `/assets/map-points`.
 *
 * @module
 */
import type { MapPage } from "./MapPage";
import type { PlacePage } from "./PlacePage";
import type { PlacesPage } from "./PlacesPage";
import type { listPlaces } from "./api";
import type { MapView } from "../../platform/map";

export {};
