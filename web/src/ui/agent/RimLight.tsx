import { useEffect, useLayoutEffect, useRef, useState, type RefObject } from "react";
import { prefersReducedMotion } from "../spring";

/** Rim-light speed along the border, px/s: the same on straight edges and round ends. */
const RUN_SPEED = 390;
const WAIT_SPEED = 150;
/** A snake's body as a share of the rim. */
const SNAKE_SHARE = 0.36;
/** Room around the shell for the halo, px. */
const GLOW_PAD = 14;
/** The rim band: the 1px border plus 1px outside it, as the light reads best. */
const BAND = 2;

export type RimMode = "off" | "run" | "wait";
const GLOW_IN_MS = 420;
const GLOW_OUT_MS = 1000;
/** Sine in-out: the light holds a beat while it slows, then dims; a fade, not a switch. */
const GLOW_OUT_EASING = "cubic-bezier(0.37, 0, 0.63, 1)";

export interface RimGeometry {
  width: number;
  height: number;
  radius: number;
}

function perimeterOf({ width, height, radius }: RimGeometry): number {
  const r = Math.min(radius, width / 2, height / 2);
  return 2 * (width - 2 * r) + 2 * (height - 2 * r) + 2 * Math.PI * r;
}

/**
 * The point `fraction` of the way round a centred rounded rectangle,
 * clockwise from the middle of its top edge.
 */
function pointOnRim(fraction: number, { width, height, radius }: RimGeometry): [number, number] {
  const r = Math.min(radius, width / 2, height / 2);
  const hw = width / 2;
  const hh = height / 2;
  const straightX = hw - r;
  const straightY = hh - r;
  const arc = (Math.PI * r) / 2;
  let s = (((fraction % 1) + 1) % 1) * perimeterOf({ width, height, radius: r });
  const corner = (cx: number, cy: number, from: number): [number, number] => {
    const a = from + (s / Math.max(arc, 1e-6)) * (Math.PI / 2);
    return [cx + r * Math.cos(a), cy + r * Math.sin(a)];
  };
  // Each leg: consume its length or land on it.
  if (s <= straightX) return [s, -hh];
  s -= straightX;
  if (s <= arc) return corner(straightX, -straightY, -Math.PI / 2);
  s -= arc;
  if (s <= 2 * straightY) return [hw, -straightY + s];
  s -= 2 * straightY;
  if (s <= arc) return corner(straightX, straightY, 0);
  s -= arc;
  if (s <= 2 * straightX) return [straightX - s, hh];
  s -= 2 * straightX;
  if (s <= arc) return corner(-straightX, straightY, Math.PI / 2);
  s -= arc;
  if (s <= 2 * straightY) return [-hw, straightY - s];
  s -= 2 * straightY;
  if (s <= arc) return corner(-straightX, -straightY, Math.PI);
  s -= arc;
  return [-straightX + s, -hh];
}

interface RimColors {
  accent: string;
  warning: string;
  base: string;
}

function readColors(el: Element): RimColors {
  const style = getComputedStyle(el);
  return {
    accent: style.getPropertyValue("--lm-accent").trim(),
    warning: style.getPropertyValue("--lm-warning").trim(),
    base: style.getPropertyValue("--lm-border-strong").trim(),
  };
}

/**
 * Strokes one snake: `length` px of rim ending at `head`, drawn as short
 * slices so its brightness can fall off along the body. `profile` maps the
 * position along the body (0 tail, 1 head) to alpha.
 */
function strokeSnake(
  ctx: CanvasRenderingContext2D,
  rim: RimGeometry,
  head: number,
  length: number,
  profile: (t: number) => number,
  sliceLength = 2,
): void {
  const perimeter = perimeterOf(rim);
  const slices = Math.max(6, Math.ceil(length / sliceLength));
  const step = length / slices / perimeter;
  let [px, py] = pointOnRim(head - length / perimeter, rim);
  for (let i = 1; i <= slices; i += 1) {
    const [x, y] = pointOnRim(head - length / perimeter + i * step, rim);
    const alpha = profile((i - 0.5) / slices);
    if (alpha > 0.004) {
      ctx.globalAlpha = alpha;
      ctx.beginPath();
      ctx.moveTo(px, py);
      ctx.lineTo(x, y);
      ctx.stroke();
    }
    px = x;
    py = y;
  }
  ctx.globalAlpha = 1;
}

/**
 * The rim light, a snake running round the border at a constant speed with a
 * constant length: head and tail travel the straight edges and the rounded
 * ends alike (a spun conic gradient races along a wide pill's long edges and
 * crawls round its ends, and its tail stretches and squeezes with the angle).
 *
 * It is painted on a canvas behind the surface, whose border turns
 * transparent while lit, so the light is a 2px band of the rim with its halo
 * outside. Every frame samples the rim path, so the snake follows the shell
 * as it springs open.
 *
 * Leaving, the snake keeps moving while it slows and dims over a long ease,
 * so a finished run comes to rest instead of switching off.
 */
export function RimLight({
  mode,
  glowRef,
  geometry,
}: {
  mode: RimMode;
  glowRef: RefObject<HTMLDivElement | null>;
  geometry: RefObject<RimGeometry>;
}) {
  const [drawn, setDrawn] = useState(mode);
  if (mode !== "off" && drawn !== mode) setDrawn(mode);
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const haloRef = useRef<HTMLCanvasElement>(null);
  const rate = useRef(1);
  const fade = useRef<Animation | null>(null);
  const decel = useRef<number | null>(null);

  useEffect(() => {
    const canvas = canvasRef.current;
    const halo = haloRef.current;
    const ctx = canvas?.getContext("2d");
    const haloCtx = halo?.getContext("2d");
    if (!canvas || !halo || !ctx || !haloCtx || drawn === "off") return;
    const running = drawn === "run";
    const speed = running ? RUN_SPEED : WAIT_SPEED;
    const reduced = prefersReducedMotion();
    let colors = readColors(canvas);
    let fraction = 0;
    let elapsed = 0;
    let last = performance.now();
    let frame = 0;
    let frames = 0;

    // Sizes a canvas to its box at device resolution and centres the rim in it.
    const prepare = (
      el: HTMLCanvasElement,
      c: CanvasRenderingContext2D,
      rim: RimGeometry,
      dpr: number,
    ) => {
      const w = el.clientWidth;
      const h = el.clientHeight;
      if (el.width !== Math.round(w * dpr)) el.width = Math.round(w * dpr);
      if (el.height !== Math.round(h * dpr)) el.height = Math.round(h * dpr);
      c.setTransform(dpr, 0, 0, dpr, 0, 0);
      c.clearRect(0, 0, w, h);
      c.translate(GLOW_PAD + rim.width / 2, GLOW_PAD + rim.height / 2);
      c.lineCap = "butt";
    };

    const paint = (now: number) => {
      const dt = Math.min(0.064, (now - last) / 1000);
      last = now;
      elapsed += dt;
      // Cheap enough to follow a theme switch within a few frames.
      if (++frames % 20 === 0) colors = readColors(canvas);

      const rim = geometry.current;
      const perimeter = Math.max(perimeterOf(rim), 1);
      if (!reduced) fraction += (dt * speed * rate.current) / perimeter;

      prepare(canvas, ctx, rim, window.devicePixelRatio || 1);
      // The halo is blurred anyway; a quarter of the pixels is plenty.
      prepare(halo, haloCtx, rim, 1);

      // The band itself, standing in for the border that stepped aside.
      ctx.lineWidth = BAND;
      ctx.strokeStyle = colors.base;
      ctx.beginPath();
      ctx.roundRect(-rim.width / 2, -rim.height / 2, rim.width, rim.height, rim.radius);
      ctx.stroke();

      // The halo is a wide, faint copy that CSS blurs on the compositor.
      haloCtx.lineWidth = 6;
      // One snake while running, two (half a lap apart) while an approval
      // waits: the same streamlined body, swelling in the middle and fading
      // at both ends. Only the wait breathes.
      const breath = running ? 1 : 0.45 + 0.55 * (0.5 - 0.5 * Math.cos((elapsed * Math.PI) / 1.3));
      const length = perimeter * SNAKE_SHARE;
      const body = (t: number) => breath * Math.sin(Math.PI * t) ** 1.4;
      const color = running ? colors.accent : colors.warning;
      ctx.strokeStyle = color;
      haloCtx.strokeStyle = color;
      ctx.lineWidth = BAND;
      for (const offset of running ? [0] : [0, 0.5]) {
        strokeSnake(haloCtx, rim, fraction + offset, length, (t) => 0.45 * body(t), 6);
        strokeSnake(ctx, rim, fraction + offset, length, body);
      }
      frame = requestAnimationFrame(paint);
    };
    frame = requestAnimationFrame(paint);
    return () => cancelAnimationFrame(frame);
  }, [drawn, geometry]);

  // Fading in and out, from wherever the last fade left off.
  useEffect(() => {
    const root = glowRef.current;
    if (!root) return;
    const current = Number(getComputedStyle(root).opacity);
    fade.current?.cancel();
    if (decel.current !== null) cancelAnimationFrame(decel.current);
    decel.current = null;

    if (mode !== "off") {
      rate.current = 1;
      fade.current = root.animate([{ opacity: current }, { opacity: 1 }], {
        duration: GLOW_IN_MS * (1 - current),
        easing: "cubic-bezier(0.2, 0, 0, 1)",
        fill: "forwards",
      });
      return;
    }
    if (drawn === "off") return;

    const animation = root.animate([{ opacity: current }, { opacity: 0 }], {
      duration: prefersReducedMotion() ? 120 : GLOW_OUT_MS,
      easing: GLOW_OUT_EASING,
      fill: "forwards",
    });
    fade.current = animation;
    const start = performance.now();
    const slow = (now: number) => {
      const t = Math.min(1, (now - start) / GLOW_OUT_MS);
      // Ease the snake's speed down to a quarter as it dims.
      rate.current = 1 - 0.75 * (1 - (1 - t) * (1 - t));
      decel.current = t < 1 ? requestAnimationFrame(slow) : null;
    };
    decel.current = requestAnimationFrame(slow);
    animation.finished.then(
      () => setDrawn("off"),
      () => {},
    );
    // Only a change of `mode` starts or reverses a fade.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [mode]);

  useEffect(
    () => () => {
      if (decel.current !== null) cancelAnimationFrame(decel.current);
    },
    [],
  );

  return (
    <div
      ref={glowRef}
      aria-hidden
      className="pointer-events-none absolute"
      style={{
        opacity: 0,
        left: -GLOW_PAD,
        top: -GLOW_PAD,
        width: `calc(100% + ${GLOW_PAD * 2}px)`,
        // Follows the shell, so the canvases hold no more pixels than the rim needs.
        height: `calc(100% + ${GLOW_PAD * 2}px)`,
      }}
    >
      {drawn !== "off" ? (
        <>
          <canvas ref={haloRef} className="absolute inset-0 size-full blur-[5px]" />
          <canvas ref={canvasRef} className="absolute inset-0 size-full" />
        </>
      ) : null}
    </div>
  );
}

/**
 * Rim geometry for a box whose radius does not change: it follows the box's
 * size through a ResizeObserver, so a growing composer keeps its light on
 * the border.
 */
export function useBoxRim(
  boxRef: RefObject<HTMLElement | null>,
  radius: number,
): RefObject<RimGeometry> {
  const geometry = useRef<RimGeometry>({ width: 0, height: 0, radius });
  useLayoutEffect(() => {
    const box = boxRef.current;
    if (!box) return;
    const measure = () => {
      geometry.current.width = box.offsetWidth;
      geometry.current.height = box.offsetHeight;
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(box);
    return () => observer.disconnect();
  }, [boxRef]);
  return geometry;
}
