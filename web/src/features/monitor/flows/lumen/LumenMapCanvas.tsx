import { useEffect, useRef, type MutableRefObject } from "react";
import { useI18n } from "@/lib/i18n.tsx";
import type { LumenMapAsset, LumenMapState } from "../../model/lumenMap";
import { MapEngine } from "./engine/MapEngine";
import { createCanvas2dRenderer } from "./render/canvas2d";

interface LumenMapCanvasProps {
  map: LumenMapState;
  /** Regions to light; the rest dim. `null` lights everything. */
  focus: ReadonlySet<string> | null;
  selectedId: string | null;
  onSelect: (assetId: string | null) => void;
  /** Accessible name. */
  label: string;
  /** Id of the element that states the facts in words. */
  describedBy: string;
  /** Filled with a lookup of the assets on the map, for the panel. */
  lookupRef: MutableRefObject<(id: string) => LumenMapAsset | undefined>;
}

const DRAG_THRESHOLD = 4;

/**
 * The map canvas. It owns the engine and the pointer, wheel, pinch, and key
 * handling; the engine owns everything drawn. The canvas is the object of the
 * page, so it is named and described, and every fact it shows is also said in
 * the status sentence and the docked panel.
 */
export function LumenMapCanvas({
  map,
  focus,
  selectedId,
  onSelect,
  label,
  describedBy,
  lookupRef,
}: LumenMapCanvasProps) {
  const { t } = useI18n();
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const engineRef = useRef<MapEngine | null>(null);
  const callbacks = useRef({ onSelect, waiting: (count: number) => String(count) });
  callbacks.current = {
    onSelect,
    waiting: (count: number) =>
      t("monitor.lumen.map.waiting", { count, defaultValue: "Not yet understood {{count}}" }),
  };

  // The engine lives as long as the canvas.
  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const renderer = createCanvas2dRenderer(canvas, () => engineRef.current?.requestDraw());
    if (!renderer) return;
    const reducedMotion = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    const engine = new MapEngine({
      renderer,
      reducedMotion,
      waitingLabel: (count) => callbacks.current.waiting(count),
      onSelect: (id) => callbacks.current.onSelect(id),
      onHover: (id) => {
        canvas.dataset.hover = id ? "true" : "false";
      },
    });
    engineRef.current = engine;
    lookupRef.current = (id) => engine.assetById(id);

    const measure = () => {
      const box = canvas.getBoundingClientRect();
      engine.resize(box.width, box.height, Math.min(window.devicePixelRatio || 1, 2));
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(canvas);

    // Pointer: one pointer pans or clicks, two pinch.
    const pointers = new Map<number, { x: number; y: number }>();
    let travelled = 0;
    let pinch = 0;
    const local = (event: PointerEvent) => {
      const box = canvas.getBoundingClientRect();
      return { x: event.clientX - box.left, y: event.clientY - box.top };
    };
    const spread = () => {
      const [a, b] = [...pointers.values()];
      return Math.hypot(a.x - b.x, a.y - b.y);
    };
    const onDown = (event: PointerEvent) => {
      pointers.set(event.pointerId, local(event));
      canvas.setPointerCapture(event.pointerId);
      travelled = 0;
      if (pointers.size === 2) pinch = spread();
    };
    const onMove = (event: PointerEvent) => {
      const at = local(event);
      const previous = pointers.get(event.pointerId);
      if (!previous) {
        if (event.pointerType === "mouse") engine.setHover(at.x, at.y);
        return;
      }
      pointers.set(event.pointerId, at);
      if (pointers.size === 2) {
        const now = spread();
        if (pinch > 0 && now > 0) {
          const [a, b] = [...pointers.values()];
          engine.zoom(now / pinch, (a.x + b.x) / 2, (a.y + b.y) / 2);
        }
        pinch = now;
        travelled = DRAG_THRESHOLD + 1;
        return;
      }
      travelled += Math.abs(at.x - previous.x) + Math.abs(at.y - previous.y);
      if (travelled > DRAG_THRESHOLD) engine.pan(at.x - previous.x, at.y - previous.y);
    };
    const onUp = (event: PointerEvent) => {
      const known = pointers.has(event.pointerId);
      const at = local(event);
      pointers.delete(event.pointerId);
      if (known && pointers.size === 0 && travelled <= DRAG_THRESHOLD) engine.click(at.x, at.y);
      pinch = 0;
    };
    const onLeave = (event: PointerEvent) => {
      if (event.pointerType === "mouse" && !pointers.has(event.pointerId))
        engine.setHover(null, null);
    };
    const onWheel = (event: WheelEvent) => {
      event.preventDefault();
      const box = canvas.getBoundingClientRect();
      // Trackpad pinch arrives as a ctrl-wheel with small deltas; both zoom.
      const factor = Math.exp(-event.deltaY * (event.ctrlKey ? 0.01 : 0.0016));
      engine.zoom(factor, event.clientX - box.left, event.clientY - box.top);
    };
    const onKey = (event: KeyboardEvent) => {
      const box = canvas.getBoundingClientRect();
      const step = 48;
      switch (event.key) {
        case "ArrowLeft":
          engine.pan(step, 0);
          break;
        case "ArrowRight":
          engine.pan(-step, 0);
          break;
        case "ArrowUp":
          engine.pan(0, step);
          break;
        case "ArrowDown":
          engine.pan(0, -step);
          break;
        case "+":
        case "=":
          engine.zoom(1.25, box.width / 2, box.height / 2);
          break;
        case "-":
          engine.zoom(0.8, box.width / 2, box.height / 2);
          break;
        case "0":
          engine.resetView();
          break;
        case "Escape":
          engine.setSelected(null);
          callbacks.current.onSelect(null);
          break;
        default:
          return;
      }
      event.preventDefault();
    };
    canvas.addEventListener("pointerdown", onDown);
    canvas.addEventListener("pointermove", onMove);
    canvas.addEventListener("pointerup", onUp);
    canvas.addEventListener("pointercancel", onUp);
    canvas.addEventListener("pointerleave", onLeave);
    canvas.addEventListener("wheel", onWheel, { passive: false });
    canvas.addEventListener("keydown", onKey);

    return () => {
      observer.disconnect();
      canvas.removeEventListener("pointerdown", onDown);
      canvas.removeEventListener("pointermove", onMove);
      canvas.removeEventListener("pointerup", onUp);
      canvas.removeEventListener("pointercancel", onUp);
      canvas.removeEventListener("pointerleave", onLeave);
      canvas.removeEventListener("wheel", onWheel);
      canvas.removeEventListener("keydown", onKey);
      engine.dispose();
      engineRef.current = null;
      lookupRef.current = () => undefined;
    };
  }, [lookupRef]);

  const data = map.status === "ready" ? map.data : null;
  const regions = map.status === "ready" ? map.regions : null;
  const regionsRef = useRef(regions);
  regionsRef.current = regions;

  // New assets, waiting list, or feed: the map is rebuilt. Names alone are not.
  useEffect(() => {
    engineRef.current?.setData(data, regionsRef.current ?? []);
  }, [data]);
  useEffect(() => {
    if (regions) engineRef.current?.setRegions(regions);
  }, [regions]);
  useEffect(() => {
    engineRef.current?.setFocus(focus);
  }, [focus]);
  useEffect(() => {
    engineRef.current?.setSelected(selectedId);
  }, [selectedId]);

  return (
    <canvas
      ref={canvasRef}
      role="application"
      tabIndex={0}
      aria-label={label}
      aria-describedby={describedBy}
      data-hover="false"
      className="absolute inset-0 block size-full cursor-grab touch-none text-on-media active:cursor-grabbing data-[hover=true]:cursor-pointer"
    />
  );
}
