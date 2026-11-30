import { useQueries } from "@tanstack/react-query";
import { $api } from "@/lib/http-commons/queryClient";
import type { components } from "@/lib/http-commons";

type Schemas = components["schemas"];

export type FocalLengthBucket = Schemas["handler.FocalLengthBucket"];
export type CameraLensCombination = Schemas["handler.CameraLensCombination"];
export type TimeBucket = Schemas["handler.TimeBucket"];

const stats = {
  staleTime: 2 * 60 * 1000,
  gcTime: 5 * 60 * 1000,
} as const;

const CAMERA_LENS_LIMIT = 8;

function scopeOf(repositoryId?: string) {
  return repositoryId ? { repository_id: repositoryId } : undefined;
}

/** Assets per focal length (millimetres), for the Insights page. */
export function useFocalLengthStats(repositoryId?: string) {
  return $api.useQuery(
    "get",
    "/api/v1/stats/focal-length",
    { params: { query: scopeOf(repositoryId) } },
    stats,
  );
}

/** The most used camera body and lens pairings. */
export function useCameraLensStats(repositoryId?: string) {
  return $api.useQuery(
    "get",
    "/api/v1/stats/camera-lens",
    { params: { query: { limit: CAMERA_LENS_LIMIT, ...scopeOf(repositoryId) } } },
    stats,
  );
}

/** Assets per hour of the day (0 to 23), by capture time. */
export function useHourlyStats(repositoryId?: string) {
  return $api.useQuery(
    "get",
    "/api/v1/stats/time-distribution",
    { params: { query: { type: "hourly", ...scopeOf(repositoryId) } } },
    stats,
  );
}

/**
 * Assets per capture year. The Server lists the years that hold assets and
 * counts assets per day within one year, so each year's count is the sum of
 * its days. Years load independently; a failed year fails the whole result so
 * the page never shows a partial total as complete.
 */
export function useYearStats(repositoryId?: string) {
  const years = $api.useQuery(
    "get",
    "/api/v1/stats/available-years",
    { params: { query: scopeOf(repositoryId) } },
    stats,
  );
  const yearList = years.data?.years ?? [];
  const perYear = useQueries({
    queries: yearList.map((year) =>
      $api.queryOptions(
        "get",
        "/api/v1/stats/daily-activity",
        { params: { query: { year, ...scopeOf(repositoryId) } } },
        stats,
      ),
    ),
  });

  const loading = years.isPending || perYear.some((query) => query.isPending);
  const failed = years.error ?? perYear.find((query) => query.error)?.error ?? null;
  const data = yearList.map((year, index) => ({
    year,
    count: (perYear[index]?.data?.data ?? []).reduce((sum, day) => sum + (day.count ?? 0), 0),
  }));

  return {
    isPending: loading,
    error: failed,
    data: loading || failed ? [] : data,
    refetch: () => Promise.all([years.refetch(), ...perYear.map((query) => query.refetch())]),
  };
}
