import { $api } from "@/lib/http-commons/queryClient";

/** The pinned results of the signed-in user. Pinboard stays readable even while
 * Lumilio Agent inference is disabled or unconfigured. */
export function useAgentPins(enabled = true) {
  return $api.useQuery("get", "/api/v1/agent/pins", {}, { enabled, retry: false });
}
