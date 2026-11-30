import { UNAVAILABLE_MAP, type LumenMapState } from "../model/lumenMap";

/**
 * The map layers of the map of meaning.
 *
 * The Server exposes none of them yet: no position per asset, no regions, no
 * colour or thumbnail atlas, no neighbours, no waiting list, no feed of
 * finished inferences. This is the one place that changes when it does: it
 * will read those endpoints and return `{ status: "ready", data }` in the
 * shape `LumenMapData` states. Every consumer already handles both.
 */
export function useLumenMap(): LumenMapState {
  return UNAVAILABLE_MAP;
}
