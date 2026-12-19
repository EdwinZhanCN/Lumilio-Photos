// Named places (web/'s usePlaces): reverse-geocoded location clusters.
import type { components } from "lumilio-api";
import { api } from "../../lib/session";

export type Place = components["schemas"]["PlaceSummaryDTO"];

export async function listPlaces(offset = 0, limit = 60, repositoryId?: string): Promise<{ places: Place[]; total: number; geocoding: boolean }> {
  const { data, error } = await api.GET("/api/v1/locations/places", { params: { query: { limit, offset, repository_id: repositoryId } } });
  if (!data) throw error ?? new Error("places failed");
  return { places: data.places ?? [], total: data.total ?? data.places?.length ?? 0, geocoding: data.geocoding_enabled ?? true };
}

/** web/'s formatPlaceQualifier: "Kyoto Prefecture, Japan" or "Japan". */
export function placeQualifier(place: Pick<Place, "region" | "country">): string {
  return [place.region, place.country].filter((part): part is string => Boolean(part?.trim())).join(", ");
}
