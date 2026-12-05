import { useBrowseScope } from "@/features/repositories";
import { $api } from "@/lib/http-commons/queryClient";

export type RoutePoint = { lat: number; lng: number };

/** One request is enough for a route; a longer Event is drawn from its newest located assets. */
const ROUTE_LIMIT = 200;

const WORLD = { south: -90, north: 90, west: -180, east: 180 } as const;

/**
 * The located assets of an Event in capture order.
 *
 * Adapter: the Server has no route endpoint, so this asks the asset list for
 * the Event's assets inside the whole-world box (only located assets have a
 * position) and orders them by capture time here. `partial` is true when the
 * Event holds more located assets than one request returns.
 */
export function useEventRoute(eventId?: string) {
  const { scopedRepositoryId } = useBrowseScope();
  const query = $api.useQuery(
    "post",
    "/api/v1/assets/list",
    {
      body: {
        filter: {
          event_id: eventId,
          repository_id: scopedRepositoryId,
          location: WORLD,
        },
        pagination: { limit: ROUTE_LIMIT, offset: 0 },
        sort_by: "date_captured",
        stack_mode: "expanded",
      },
    },
    { enabled: Boolean(eventId), staleTime: 60_000, refetchOnWindowFocus: false },
  );

  const located = (query.data?.items ?? []).flatMap((item) => {
    const asset = item.media_item?.primary_asset ?? item.stack?.cover?.primary_asset;
    if (asset?.gps_latitude === undefined || asset.gps_longitude === undefined) return [];
    return [
      { at: Date.parse(asset.taken_time ?? ""), lat: asset.gps_latitude, lng: asset.gps_longitude },
    ];
  });
  const points: RoutePoint[] = located
    .filter((point) => Number.isFinite(point.at))
    .sort((a, b) => a.at - b.at)
    .map(({ lat, lng }) => ({ lat, lng }));

  return {
    points,
    isPending: query.isPending,
    partial: (query.data?.total_visible ?? 0) > (query.data?.items?.length ?? 0),
  };
}
