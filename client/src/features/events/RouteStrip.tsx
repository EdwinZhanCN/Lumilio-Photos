// web/'s RouteStrip on nsh's Canvas: an Event's route as one thin line on a
// neutral strip, start and end marked. It draws once a session, over 700 ms
// (an animated dash offset, so the animation runs without JS), and is simply
// there under reduced motion. Draws nothing unless two distinct places exist.
import { Canvas, createAnimatedValue, reduceMotion, token, untracked, View } from "nsh";
import { api } from "../../lib/session";

export type RoutePoint = { lat: number; lng: number };

const HEIGHT = 120;
const PAD = 16;
const DRAW_MS = 700;
/** One request is enough for a route (web/'s ROUTE_LIMIT). */
const ROUTE_LIMIT = 200;
const WORLD = { south: -90, north: 90, west: -180, east: 180 } as const;

/** Keys already drawn in this session: the route draws once and never again. */
const drawn = new Set<string>();

/** Equirectangular, with longitude shortened by latitude so the shape is true (web/'s project). */
export function project(points: RoutePoint[], width: number): [number, number][] {
  const lats = points.map((p) => p.lat);
  const lngs = points.map((p) => p.lng);
  const minLat = Math.min(...lats);
  const maxLat = Math.max(...lats);
  const minLng = Math.min(...lngs);
  const maxLng = Math.max(...lngs);
  const k = Math.cos((((minLat + maxLat) / 2) * Math.PI) / 180);
  const spanX = Math.max((maxLng - minLng) * k, 1e-9);
  const spanY = Math.max(maxLat - minLat, 1e-9);
  const scale = Math.min((width - 2 * PAD) / spanX, (HEIGHT - 2 * PAD) / spanY);
  const offsetX = (width - spanX * scale) / 2;
  const offsetY = (HEIGHT - spanY * scale) / 2;
  return points.map((p) => [offsetX + (p.lng - minLng) * k * scale, offsetY + (maxLat - p.lat) * scale]);
}

/** Consecutive repeats of one place are one point. */
export function distinctPoints(points: RoutePoint[]): RoutePoint[] {
  return points.filter((point, index) => index === 0 || point.lat !== points[index - 1]!.lat || point.lng !== points[index - 1]!.lng);
}

/**
 * The located assets of an Event in capture order (web/'s useEventRoute): the
 * Server has no route endpoint, so the asset list is asked for the Event's
 * assets inside the whole-world box (only located assets have a position).
 */
export async function loadEventRoute(eventId: string): Promise<RoutePoint[]> {
  const { data } = await api.POST("/api/v1/assets/list", {
    body: { filter: { event_id: eventId, location: WORLD }, pagination: { limit: ROUTE_LIMIT, offset: 0 }, sort_by: "date_captured", stack_mode: "expanded" } as never,
  });
  type Asset = { gps_latitude?: number; gps_longitude?: number; taken_time?: string };
  const items = ((data as { items?: { media_item?: { primary_asset?: Asset }; stack?: { cover?: { primary_asset?: Asset } } }[] } | undefined)?.items ?? []);
  return items
    .flatMap((item) => {
      const asset = item.media_item?.primary_asset ?? item.stack?.cover?.primary_asset;
      if (asset?.gps_latitude === undefined || asset.gps_longitude === undefined) return [];
      return [{ at: Date.parse(asset.taken_time ?? ""), lat: asset.gps_latitude, lng: asset.gps_longitude }];
    })
    .filter((point) => Number.isFinite(point.at))
    .sort((a, b) => a.at - b.at)
    .map(({ lat, lng }) => ({ lat, lng }));
}

export function RouteStrip(props: { points: RoutePoint[]; playKey: string; label: string }) {
  // Whether this strip animates is decided once, when it appears.
  const skip = untracked(() => reduceMotion() || drawn.has(props.playKey));
  const reveal = createAnimatedValue(skip ? 0 : 1);
  const endAlpha = createAnimatedValue(skip ? 1 : 0);
  let started = false;
  return (
    <>
      {distinctPoints(props.points).length >= 2 ? (
        <View role="image" accessibilityLabel={props.label} class="h-30 overflow-hidden rounded-sm border border-border bg-bg-sunken">
          <Canvas
            style={{ flex: 1 }}
            draw={(cx, size) => {
              const points = distinctPoints(props.points);
              if (points.length < 2 || size.width <= 2 * PAD) return;
              const xy = project(points, size.width);
              let length = 0;
              for (let i = 1; i < xy.length; i++) length += Math.hypot(xy[i]![0] - xy[i - 1]![0], xy[i]![1] - xy[i - 1]![1]);
              const fg = token("fg");
              cx.strokeStyle = token("fg-muted");
              cx.lineWidth = 1.5;
              cx.lineJoin = "round";
              cx.lineCap = "round";
              // The dash is the whole route; its offset moves from the route's
              // length (hidden) to 0 (drawn).
              cx.setLineDash([length, length]);
              cx.lineDashOffset = reveal.interpolate({ inputRange: [0, 1], outputRange: [0, length] });
              cx.beginPath();
              xy.forEach(([x, y], i) => (i === 0 ? cx.moveTo(x, y) : cx.lineTo(x, y)));
              cx.stroke();
              cx.setLineDash([]);
              const [sx, sy] = xy[0]!;
              const [ex, ey] = xy[xy.length - 1]!;
              cx.fillStyle = fg;
              cx.beginPath();
              cx.arc(sx, sy, 3.5, 0, Math.PI * 2);
              cx.fill();
              cx.globalAlpha = endAlpha;
              cx.fillStyle = token("bg-sunken");
              cx.strokeStyle = fg;
              cx.beginPath();
              cx.arc(ex, ey, 3.5, 0, Math.PI * 2);
              cx.fill();
              cx.stroke();
              cx.globalAlpha = 1;
              if (!skip && !started) {
                started = true;
                drawn.add(props.playKey);
                void reveal.timing(0, { duration: DRAW_MS }).then(() => endAlpha.timing(1, { duration: 120 }));
              }
            }}
          />
        </View>
      ) : null}
    </>
  );
}
