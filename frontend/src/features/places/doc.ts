/**
 * # Places
 *
 * Places owns where photographs were taken: named places (with geocoding on), a
 * place's wall, and the Map of every located photo.
 *
 * ## State
 *
 * The Map is an inline Leaflet page in a WebView; the page keeps the viewport in
 * the URL and hands the map the viewport's photos after each move.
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

export {};
