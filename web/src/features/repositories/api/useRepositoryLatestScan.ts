import { $api } from "@/lib/http-commons/queryClient";

/**
 * The most recent scan of one Repository. The storage view carries only the
 * scan's status, so the time of the last scan is read from its latest run. A
 * Repository that was never scanned answers 404, which is a normal "never",
 * not a failure.
 */
export function useRepositoryLatestScan(repositoryId: string) {
  const query = $api.useQuery(
    "get",
    "/api/v1/storage/repositories/{id}/verifications/latest",
    { params: { path: { id: repositoryId } } },
    { enabled: Boolean(repositoryId), staleTime: 15_000, retry: false },
  );
  const run = query.data;
  return {
    isLoading: query.isLoading,
    /** When the last scan finished, or started while it is still running. */
    at: run?.finished_at ?? run?.started_at ?? run?.created_at ?? null,
  };
}
