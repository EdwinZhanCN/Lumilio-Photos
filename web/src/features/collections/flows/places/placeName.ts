import type { LocationCluster, MapSelection } from "@/features/assets/map";

/**
 * The human name of the place a selection covers, or `null`.
 *
 * Map points carry coordinates only. A name is shown when exactly one geocoded
 * location cluster has its centre inside the selection's bounds (padded a
 * little so a single photograph still matches its own cluster). A geohash or
 * a raw coordinate is never a name.
 */
export function placeNameFor(
  selection: MapSelection,
  clusters: readonly LocationCluster[],
): string | null {
  const [[south, west], [north, east]] = selection.bounds;
  const pad = 0.02;
  const inside = clusters.filter((cluster) => {
    const lat = cluster.centroid_latitude;
    const lng = cluster.centroid_longitude;
    return (
      cluster.geocode_status === "resolved" &&
      Boolean(cluster.label || cluster.city) &&
      typeof lat === "number" &&
      typeof lng === "number" &&
      lat >= south - pad &&
      lat <= north + pad &&
      lng >= west - pad &&
      lng <= east + pad
    );
  });
  if (inside.length !== 1) return null;
  return inside[0].city || inside[0].label || null;
}
