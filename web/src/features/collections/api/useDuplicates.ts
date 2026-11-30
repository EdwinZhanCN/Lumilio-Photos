import { useMemo } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { $api } from "@/lib/http-commons/queryClient";
import type {
  DuplicateGroup,
  DuplicateStatus,
  MergeDuplicateGroupRequest,
} from "@/lib/duplicates/types";

function isDuplicateQueryKey(queryKey: readonly unknown[]) {
  return (
    queryKey[0] === "get" &&
    (queryKey[1] === "/api/v1/duplicates/summary" || queryKey[1] === "/api/v1/duplicates/groups")
  );
}

function isAssetsQueryKey(queryKey: readonly unknown[]) {
  return (
    queryKey[0] === "get" &&
    typeof queryKey[1] === "string" &&
    queryKey[1].startsWith("/api/v1/assets")
  );
}

/**
 * Loads the Utilities Rail summary card data.
 */
export function useDuplicateSummary(repositoryId?: string) {
  return $api.useQuery("get", "/api/v1/duplicates/summary", {
    params: {
      query: repositoryId ? { repository_id: repositoryId } : {},
    },
  });
}

interface UseDuplicateGroupsOptions {
  repositoryId?: string;
  status?: DuplicateStatus;
  limit?: number;
}

interface DetectMutationVariables {
  repositoryId: string;
}

/**
 * Triggers a synchronous duplicate detection run for one repository.
 * On success, every duplicate query is invalidated so the UI reflects the new
 * graph immediately.
 */
export function useDetectDuplicates() {
  const queryClient = useQueryClient();
  const mutation = $api.useMutation("post", "/api/v1/duplicates/detect");

  return useMutation({
    mutationFn: async ({ repositoryId }: DetectMutationVariables) => {
      const result = await mutation.mutateAsync({
        body: { repository_id: repositoryId },
      });
      return result;
    },
    onSuccess: async () => {
      await queryClient.invalidateQueries({
        predicate: (query) => isDuplicateQueryKey(query.queryKey),
      });
    },
  });
}

interface MergeMutationVariables {
  groupId: string;
  body: MergeDuplicateGroupRequest;
}

export function useMergeDuplicateGroup() {
  const queryClient = useQueryClient();
  const mutation = $api.useMutation("post", "/api/v1/duplicates/groups/{id}/merge");

  return useMutation({
    mutationFn: async ({ groupId, body }: MergeMutationVariables) => {
      const result = await mutation.mutateAsync({
        params: { path: { id: groupId } },
        body,
      });
      return result;
    },
    onSuccess: async () => {
      await queryClient.invalidateQueries({
        predicate: (query) => isDuplicateQueryKey(query.queryKey),
      });
      // Re-fetch the asset list grids too because some assets just got
      // soft-deleted under our feet.
      await queryClient.invalidateQueries({
        predicate: (query) => isAssetsQueryKey(query.queryKey),
      });
    },
  });
}

interface DismissMutationVariables {
  groupId: string;
}

export function useDismissDuplicateGroup() {
  const queryClient = useQueryClient();
  const mutation = $api.useMutation("post", "/api/v1/duplicates/groups/{id}/dismiss");

  return useMutation({
    mutationFn: async ({ groupId }: DismissMutationVariables) => {
      await mutation.mutateAsync({
        params: { path: { id: groupId } },
      });
    },
    onSuccess: async () => {
      await queryClient.invalidateQueries({
        predicate: (query) => isDuplicateQueryKey(query.queryKey),
      });
    },
  });
}

/**
 * Loads the sets of the Duplicates review page a page at a time, so the page
 * can offer Load more instead of silently stopping at the first page.
 */
export function useDuplicateGroupList({
  repositoryId,
  status = "pending",
  limit = 20,
}: UseDuplicateGroupsOptions): {
  groups: DuplicateGroup[];
  total: number;
  isLoading: boolean;
  isError: boolean;
  error: unknown;
  refetch: () => Promise<unknown>;
  hasNextPage: boolean;
  isFetchingNextPage: boolean;
  isFetchNextPageError: boolean;
  fetchNextPage: () => Promise<unknown>;
} {
  const query = $api.useInfiniteQuery(
    "get",
    "/api/v1/duplicates/groups",
    {
      params: { query: { repository_id: repositoryId, status, limit } },
    },
    {
      pageParamName: "offset",
      initialPageParam: 0,
      getNextPageParam: (lastPage, _pages, lastPageParam) => {
        const loaded = lastPage?.groups?.length ?? 0;
        const offset = Number(lastPageParam ?? 0) || 0;
        const total = lastPage?.total;
        if (loaded === 0) return undefined;
        const next = offset + loaded;
        return typeof total === "number" ? (next < total ? next : undefined) : undefined;
      },
    },
  );

  const groups = useMemo(() => {
    const seen = new Set<string>();
    const merged: DuplicateGroup[] = [];
    for (const page of query.data?.pages ?? []) {
      for (const group of page.groups ?? []) {
        if (!group.group_id || seen.has(group.group_id)) continue;
        seen.add(group.group_id);
        merged.push(group);
      }
    }
    return merged;
  }, [query.data?.pages]);

  return {
    groups,
    total: query.data?.pages?.[0]?.total ?? 0,
    isLoading: query.isPending,
    isError: query.isError && !query.isFetchNextPageError,
    error: query.error,
    refetch: query.refetch,
    hasNextPage: query.hasNextPage,
    isFetchingNextPage: query.isFetchingNextPage,
    isFetchNextPageError: query.isFetchNextPageError,
    fetchNextPage: query.fetchNextPage,
  };
}
