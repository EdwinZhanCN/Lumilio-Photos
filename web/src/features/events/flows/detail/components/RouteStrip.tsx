import { useEffect, useRef, useState } from "react";
import type { RoutePoint } from "../../../api/useEventRoute";
import { useReducedMotion } from "../../../model/useReducedMotion";

export interface RouteStripProps {
  /** Located assets in capture order. */
  points: RoutePoint[];
  /** Identity of what is drawn: the line draws once per key. */
  playKey: string;
  /** What the strip says to a screen reader. */
  label: string;
}

const HEIGHT = 120;
const PAD = 16;
const DRAW_MS = 700;

/** Keys already drawn in this session: the route draws once and never again. */
const drawn = new Set<string>();

/** Forget what has drawn. Tests only. */
export function resetRouteStripPlays() {
  drawn.clear();
}

function project(points: RoutePoint[], width: number): [number, number][] {
  const lats = points.map((p) => p.lat);
  const lngs = points.map((p) => p.lng);
  const minLat = Math.min(...lats);
  const maxLat = Math.max(...lats);
  const minLng = Math.min(...lngs);
  const maxLng = Math.max(...lngs);
  // Equirectangular, with longitude shortened by latitude so the shape is true.
  const k = Math.cos((((minLat + maxLat) / 2) * Math.PI) / 180);
  const spanX = Math.max((maxLng - minLng) * k, 1e-9);
  const spanY = Math.max(maxLat - minLat, 1e-9);
  const scale = Math.min((width - 2 * PAD) / spanX, (HEIGHT - 2 * PAD) / spanY);
  const offsetX = (width - spanX * scale) / 2;
  const offsetY = (HEIGHT - spanY * scale) / 2;
  return points.map((p) => [
    offsetX + (p.lng - minLng) * k * scale,
    offsetY + (maxLat - p.lat) * scale,
  ]);
}

/**
 * An Event's route as one thin line on a neutral strip, start and end marked.
 * It draws once, over 700 ms, and then stays; under reduced motion it is simply
 * there. Nothing is fetched: the ground is plain, the path is the information.
 * Draws nothing unless the points hold two distinct places.
 */
export function RouteStrip({ points, playKey, label }: RouteStripProps) {
  const reduced = useReducedMotion();
  const ref = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);
  const [skip] = useState(() => reduced || drawn.has(playKey));
  const [drawing, setDrawing] = useState(false);

  useEffect(() => {
    const node = ref.current;
    if (!node) return;
    setWidth(node.clientWidth);
    const observer = new ResizeObserver(() => setWidth(node.clientWidth));
    observer.observe(node);
    return () => observer.disconnect();
  }, []);

  const distinct = points.filter(
    (point, index) =>
      index === 0 || point.lat !== points[index - 1].lat || point.lng !== points[index - 1].lng,
  );
  const drawable = distinct.length >= 2 && width > 2 * PAD;

  useEffect(() => {
    if (skip || !drawable) return;
    const frame = requestAnimationFrame(() => {
      drawn.add(playKey);
      setDrawing(true);
    });
    return () => cancelAnimationFrame(frame);
  }, [skip, drawable, playKey]);

  if (distinct.length < 2) return null;

  const xy = drawable ? project(distinct, width) : [];
  const start = xy[0];
  const end = xy[xy.length - 1];
  const hidden = !skip && !drawing;

  return (
    <div
      ref={ref}
      role="img"
      aria-label={label}
      className="h-30 w-full overflow-hidden rounded-sm border border-border bg-bg-sunken text-fg-muted"
    >
      {drawable ? (
        <svg width={width} height={HEIGHT} viewBox={`0 0 ${width} ${HEIGHT}`} aria-hidden="true">
          <path
            d={xy
              .map(([x, y], i) => `${i === 0 ? "M" : "L"}${x.toFixed(1)} ${y.toFixed(1)}`)
              .join(" ")}
            fill="none"
            stroke="currentColor"
            strokeWidth={1.5}
            strokeLinejoin="round"
            strokeLinecap="round"
            pathLength={1}
            vectorEffect="non-scaling-stroke"
            {...(skip
              ? {}
              : {
                  strokeDasharray: 1,
                  strokeDashoffset: hidden ? 1 : 0,
                  style: {
                    transition: drawing
                      ? `stroke-dashoffset ${DRAW_MS}ms cubic-bezier(0.2, 0, 0, 1)`
                      : "none",
                  },
                })}
          />
          <circle cx={start[0]} cy={start[1]} r={3.5} className="fill-fg" />
          <circle
            cx={end[0]}
            cy={end[1]}
            r={3.5}
            strokeWidth={1.5}
            className="fill-bg-sunken stroke-fg"
            style={
              skip
                ? undefined
                : {
                    opacity: drawing ? 1 : 0,
                    transition: `opacity 120ms ease ${drawing ? DRAW_MS : 0}ms`,
                  }
            }
          />
        </svg>
      ) : null}
    </div>
  );
}
