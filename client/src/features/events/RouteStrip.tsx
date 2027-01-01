// web/'s RouteStrip on nsh's Canvas: an Event's route as one thin line on a
// neutral strip, start and end marked. It draws once a session, over 700 ms
// (an animated dash offset, so the animation runs without JS), and is simply
// there under reduced motion. Draws nothing for fewer than two points.
import { Canvas, createAnimatedValue, reduceMotion, token, untracked, View } from "nsh";
import { api } from "../../lib/session";

export type RoutePoint = { lat: number; lng: number };

const HEIGHT = 120;
const PAD = 16;
const DRAW_MS = 700;

/** Keys already drawn in this session: the route draws once and never again. */
const drawn = new Set<string>();

/** Equirectangular, with longitude shortened by latitude so the shape is true (web/'s project). */
export function project(points: RoutePoint[], width: number): [number, number][] {
  let [minLat, maxLat, minLng, maxLng] = [Infinity, -Infinity, Infinity, -Infinity];
  for (const { lat, lng } of points) {
    minLat = Math.min(minLat, lat);
    maxLat = Math.max(maxLat, lat);
    minLng = Math.min(minLng, lng);
    maxLng = Math.max(maxLng, lng);
  }
  const k = Math.cos((((minLat + maxLat) / 2) * Math.PI) / 180);
  const spanX = Math.max((maxLng - minLng) * k, 1e-9);
  const spanY = Math.max(maxLat - minLat, 1e-9);
  const scale = Math.min((width - 2 * PAD) / spanX, (HEIGHT - 2 * PAD) / spanY);
  const offsetX = (width - spanX * scale) / 2;
  const offsetY = (HEIGHT - spanY * scale) / 2;
  return points.map((p) => [offsetX + (p.lng - minLng) * k * scale, offsetY + (maxLat - p.lat) * scale]);
}

/** Where the Event was photographed, in capture order; the Server counts a stay in one spot once. */
export async function loadEventRoute(eventId: string): Promise<RoutePoint[]> {
  const { data } = await api.GET("/api/v1/events/{id}/route", { params: { path: { id: eventId } } });
  return (data?.points ?? []).map(({ latitude, longitude }) => ({ lat: latitude, lng: longitude }));
}

export function RouteStrip(props: { points: RoutePoint[]; playKey: string; label: string }) {
  // Whether this strip animates is decided once, when it appears.
  const skip = untracked(() => reduceMotion() || drawn.has(props.playKey));
  const reveal = createAnimatedValue(skip ? 0 : 1);
  const endAlpha = createAnimatedValue(skip ? 1 : 0);
  let started = false;
  return (
    <>
      {props.points.length >= 2 ? (
        <View role="image" accessibilityLabel={props.label} class="h-30 overflow-hidden rounded-sm border border-border bg-bg-sunken">
          <Canvas
            style={{ flex: 1 }}
            draw={(cx, size) => {
              const points = props.points;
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
