import { useEffect, useMemo } from "react";
import type { components } from "@/lib/http-commons/schema.d.ts";
import { $api } from "@/lib/http-commons/queryClient";
import type { MapViewport } from "./types";

type Schemas = components["schemas"];
type AssetMapPointDTO = Schemas["AssetMapPointDTO"];
export type MapPhotoPoint = AssetMapPointDTO;

const DEFAULT_PAGE_SIZE = 1000;

function wrapLongitude(lng: number): number {
  if (lng >= -180 && lng <= 180) return lng;
  const wrapped = ((((lng + 180) % 360) + 360) % 360) - 180;
  return wrapped === -180 && lng > 0 ? 180 : wrapped;
}

/**
 * Normalizes Leaflet viewport bounds into the [-180, 180] / [-90, 90] range
 * required by `/api/v1/assets/map-points`. Spans covering 360° or more map to
 * the full longitude range; narrower spans across the antimeridian wrap into
 * `west > east`, which the Server handles as a split longitude query.
 */
export function normalizeViewportBBox(
  bbox: readonly [number, number, number, number],
): [number, number, number, number] {
  const [west, south, east, north] = bbox;
  const clampedSouth = Math.max(-90, Math.min(90, south));
  const clampedNorth = Math.max(clampedSouth, Math.min(90, north));
  if (east - west >= 360) {
    return [-180, clampedSouth, 180, clampedNorth];
  }
  return [wrapLongitude(west), clampedSouth, wrapLongitude(east), clampedNorth];
}

export type UseMapPhotoAssetsOptions = {
  repositoryId?: string;
  viewport?: MapViewport | null;
  enabled?: boolean;
  autoFetchAll?: boolean;
  pageSize?: number;
};

export function useMapPhotoAssets(options: UseMapPhotoAssetsOptions = {}) {
  const {
    repositoryId,
    viewport,
    enabled = true,
    autoFetchAll = false,
    pageSize = DEFAULT_PAGE_SIZE,
  } = options;
  const viewportQuery = useMemo(() => {
    if (!viewport) return undefined;
    const [west, south, east, north] = normalizeViewportBBox(viewport.bbox);
    return { west, south, east, north };
  }, [viewport]);

  const query = $api.useInfiniteQuery(
    "get",
    "/api/v1/assets/map-points",
    {
      params: {
        query: {
          limit: pageSize,
          repository_id: repositoryId,
          ...viewportQuery,
        },
      },
    },
    {
      pageParamName: "offset",
      initialPageParam: 0,
      enabled,
      staleTime: 2 * 60 * 1000,
      gcTime: 2 * 60 * 1000,
      retry: 1,
      getNextPageParam: (lastPage, _allPages, lastPageParam) => {
        const pagePoints = lastPage?.points ?? [];
        const total = lastPage?.total;
        const offset = Number(lastPageParam ?? 0) || 0;
        if (pagePoints.length === 0) return undefined;

        if (typeof total === "number") {
          return offset + pagePoints.length < total ? offset + pagePoints.length : undefined;
        }

        return pagePoints.length >= pageSize ? offset + pagePoints.length : undefined;
      },
    },
  );

  useEffect(() => {
    if (
      !autoFetchAll ||
      !query.hasNextPage ||
      query.isFetchingNextPage ||
      query.isLoading ||
      query.isError
    ) {
      return;
    }

    void query.fetchNextPage();
  }, [
    autoFetchAll,
    query.fetchNextPage,
    query.hasNextPage,
    query.isError,
    query.isFetchingNextPage,
    query.isLoading,
  ]);

  const allPoints = useMemo(() => {
    const pages = query.data?.pages ?? [];
    const merged: MapPhotoPoint[] = [];
    const seen = new Set<string>();

    for (const page of pages) {
      const points = page.points ?? [];
      for (const point of points) {
        const assetId = point.asset_id;
        if (!assetId || seen.has(assetId)) {
          continue;
        }
        seen.add(assetId);
        merged.push(point);
      }
    }

    return merged;
  }, [query.data?.pages]);

  const totalPhotos = query.data?.pages?.reduce((maxTotal, page) => {
    const total = page.total;
    if (typeof total !== "number") {
      return maxTotal;
    }
    return Math.max(maxTotal, total);
  }, 0);

  return {
    points: allPoints,
    loadedPhotos: allPoints.length,
    totalPhotos: totalPhotos && totalPhotos > 0 ? totalPhotos : undefined,
    ...query,
  };
}
