// Named places (web/'s usePlaces): reverse-geocoded location clusters.
import type { components } from "lumilio-api";
import { api } from "../../lib/session";

export type Place = components["schemas"]["PlaceSummaryDTO"];

export async function listPlaces(offset = 0, limit = 60): Promise<{ places: Place[]; total: number }> {
  const { data, error } = await api.GET("/api/v1/locations/places", { params: { query: { limit, offset } } } as never);
  if (!data) throw error ?? new Error("places failed");
  const page = data as { places?: Place[]; total?: number };
  return { places: page.places ?? [], total: page.total ?? 0 };
}

/** web/'s formatPlaceQualifier: "Kyoto Prefecture, Japan" or "Japan". */
export function placeQualifier(place: Pick<Place, "region" | "country">): string {
  return [place.region, place.country].filter((part): part is string => Boolean(part?.trim())).join(", ");
}
