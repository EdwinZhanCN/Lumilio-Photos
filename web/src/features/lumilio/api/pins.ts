import { $api } from "@/lib/http-commons/queryClient";

/** The pinned results of the signed-in user. The endpoint exists only while the
 * assistant is enabled, so callers pass `enabled` from the capability state. */
export function useAgentPins(enabled: boolean) {
  return $api.useQuery("get", "/api/v1/agent/pins", {}, { enabled, retry: false });
}
