import { useMemo } from "react";
import { $api } from "@/lib/http-commons/queryClient";
import type { components } from "@/lib/http-commons/schema";

export type PlaceSummaryDTO = components["schemas"]["PlaceSummaryDTO"];

const PAGE_SIZE = 60;

/** Formats the secondary location qualifier ("Kyoto Prefecture, Japan" or "Japan"). */
export function formatPlaceQualifier(place: Pick<PlaceSummaryDTO, "region" | "country">): string {
  return [place.region, place.country]
    .filter((part): part is string => Boolean(part?.trim()))
    .join(", ");
}

/** Paginates named places grouped from reverse-geocoded location clusters. */
export function usePlaces(repositoryId?: string) {
  return $api.useInfiniteQuery(
    "get",
    "/api/v1/locations/places",
    {
      params: {
        query: {
          limit: PAGE_SIZE,
          repository_id: repositoryId,
        },
      },
    },
    {
      initialPageParam: 0,
      pageParamName: "offset",
      staleTime: 60_000,
      gcTime: 5 * 60_000,
      getNextPageParam: (lastPage, _pages, lastPageParam) => {
        const offset = Number(lastPageParam ?? 0) || 0;
        const loaded = lastPage?.places?.length ?? 0;
        const total = lastPage?.total ?? 0;
        return offset + loaded < total ? offset + loaded : undefined;
      },
    },
  );
}

/** Looks up one place's metadata from the named-places endpoint for PlaceDetails. */
export function usePlaceSummary(placeKey: string | undefined, repositoryId?: string) {
  const query = $api.useQuery(
    "get",
    "/api/v1/locations/places",
    {
      params: {
        query: {
          limit: 500,
          repository_id: repositoryId,
        },
      },
    },
    {
      enabled: Boolean(placeKey),
      staleTime: 60_000,
    },
  );

  const place = useMemo(
    () => query.data?.places?.find((item) => item.place_key === placeKey),
    [query.data?.places, placeKey],
  );

  return { place, isLoading: query.isLoading, isError: query.isError };
}
