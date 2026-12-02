/**
 * A closed-form damped harmonic oscillator, parameterised the way Apple's
 * SwiftUI springs are: `response` (the period of the undamped motion, in
 * seconds) and `dampingFraction` (ζ; 1 is critical, below 1 overshoots).
 *
 *   stiffness k = (2π / response)²        (mass 1)
 *   damping   c = 4π · ζ / response
 *
 * Every frame is solved analytically from the current position and velocity,
 * so a spring stays stable at any frame rate and — the property everything in
 * the island leans on — it can be retargeted mid-flight without losing its
 * momentum: a pill that is still growing when the user collapses it turns
 * around in one continuous curve instead of restarting.
 */
export interface SpringConfig {
  /** Seconds for one undamped oscillation; smaller is snappier. */
  response: number;
  /** ζ. 1 settles without overshoot; 0.7 bounces once, visibly. */
  dampingFraction: number;
}

/** Named feels, tuned together so the island reads as one material. */
export const springs = {
  /** The shell growing into its expanded form: one soft, liquid overshoot. */
  morph: { response: 0.5, dampingFraction: 0.76 },
  /** The shell settling back into a pill: decisive, no bounce. */
  settle: { response: 0.38, dampingFraction: 0.92 },
  /** Content and icons arriving. */
  content: { response: 0.42, dampingFraction: 0.84 },
  /** A trace card turning into a pill and back. */
  shared: { response: 0.52, dampingFraction: 0.86 },
  /** Press feedback and the hover highlight: quick, alive, barely bouncing. */
  snappy: { response: 0.3, dampingFraction: 0.78 },
  /** A finger letting go of a rubber band. */
  release: { response: 0.36, dampingFraction: 0.82 },
  /** A nudge that wobbles once and stops. */
  wobble: { response: 0.34, dampingFraction: 0.5 },
} satisfies Record<string, SpringConfig>;

function coefficients({ response, dampingFraction }: SpringConfig) {
  const omega = (2 * Math.PI) / Math.max(response, 0.0001);
  return { omega, zeta: Math.max(dampingFraction, 0) };
}

/**
 * Advances `(x, v)` toward `target` by `dt` seconds and returns the new state.
 * Pure; used by both the live `Spring` and the easing sampler.
 */
export function solveSpring(
  x: number,
  v: number,
  target: number,
  config: SpringConfig,
  dt: number,
): [number, number] {
  const { omega, zeta } = coefficients(config);
  const x0 = x - target;
  if (zeta < 1) {
    const wd = omega * Math.sqrt(1 - zeta * zeta);
    const a = x0;
    const b = (v + zeta * omega * x0) / wd;
    const decay = Math.exp(-zeta * omega * dt);
    const cos = Math.cos(wd * dt);
    const sin = Math.sin(wd * dt);
    const xt = decay * (a * cos + b * sin);
    const vt = decay * ((b * wd - zeta * omega * a) * cos - (a * wd + zeta * omega * b) * sin);
    return [target + xt, vt];
  }
  if (zeta === 1) {
    const b = v + omega * x0;
    const decay = Math.exp(-omega * dt);
    return [target + (x0 + b * dt) * decay, (v - omega * b * dt) * decay];
  }
  const root = omega * Math.sqrt(zeta * zeta - 1);
  const r1 = -zeta * omega + root;
  const r2 = -zeta * omega - root;
  const c2 = (v - r1 * x0) / (r2 - r1);
  const c1 = x0 - c2;
  const e1 = Math.exp(r1 * dt);
  const e2 = Math.exp(r2 * dt);
  return [target + c1 * e1 + c2 * e2, c1 * r1 * e1 + c2 * r2 * e2];
}

export function prefersReducedMotion(): boolean {
  return (
    typeof window !== "undefined" &&
    typeof window.matchMedia === "function" &&
    window.matchMedia("(prefers-reduced-motion: reduce)").matches
  );
}

type Listener = (value: number, velocity: number) => void;

/**
 * One animated number. It never re-renders React: `onChange` writes straight
 * to the DOM on each animation frame.
 */
export class Spring {
  value: number;
  velocity = 0;
  target: number;
  config: SpringConfig;
  private frame: number | null = null;
  private last = 0;
  private readonly listeners = new Set<Listener>();
  private readonly restListeners = new Set<() => void>();
  /** Settles when both distance and speed fall below this, in value units. */
  precision: number;

  constructor(initial: number, config: SpringConfig, precision = 0.01) {
    this.value = initial;
    this.target = initial;
    this.config = config;
    this.precision = precision;
  }

  get resting(): boolean {
    return this.frame === null;
  }

  subscribe(listener: Listener): () => void {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  onRest(listener: () => void): () => void {
    this.restListeners.add(listener);
    return () => this.restListeners.delete(listener);
  }

  /** Retargets, keeping the current velocity unless one is given. */
  set(target: number, options: { config?: SpringConfig; velocity?: number } = {}): void {
    if (options.config) this.config = options.config;
    if (options.velocity !== undefined) this.velocity = options.velocity;
    this.target = target;
    if (prefersReducedMotion()) {
      this.jump(target);
      return;
    }
    if (
      Math.abs(this.value - target) < this.precision &&
      Math.abs(this.velocity) < this.precision
    ) {
      this.jump(target);
      return;
    }
    this.start();
  }

  /** Adds velocity without moving the target: a kick that rings out. */
  impulse(velocity: number, config?: SpringConfig): void {
    if (prefersReducedMotion()) return;
    if (config) this.config = config;
    this.velocity += velocity;
    this.start();
  }

  /** Moves instantly, killing any motion. */
  jump(value: number): void {
    this.stop();
    this.value = value;
    this.target = value;
    this.velocity = 0;
    this.emit();
    for (const listener of this.restListeners) listener();
  }

  stop(): void {
    if (this.frame !== null) cancelAnimationFrame(this.frame);
    this.frame = null;
  }

  private start(): void {
    if (this.frame !== null) return;
    this.last = performance.now();
    this.frame = requestAnimationFrame(this.tick);
  }

  private readonly tick = (now: number) => {
    // Clamp the step so a backgrounded tab resumes from where it was, not
    // from a single enormous leap.
    const dt = Math.min(0.064, Math.max(0, (now - this.last) / 1000));
    this.last = now;
    const [x, v] = solveSpring(this.value, this.velocity, this.target, this.config, dt);
    this.value = x;
    this.velocity = v;
    const settled = Math.abs(x - this.target) < this.precision && Math.abs(v) < this.precision * 10;
    if (settled) {
      this.value = this.target;
      this.velocity = 0;
      this.frame = null;
      this.emit();
      for (const listener of this.restListeners) listener();
      return;
    }
    this.emit();
    this.frame = requestAnimationFrame(this.tick);
  };

  private emit(): void {
    for (const listener of this.listeners) listener(this.value, this.velocity);
  }
}

// ---------------------------------------------------------------------------
// Springs baked into CSS `linear()` easing, for one-shot WAAPI animations and
// CSS transitions that do not need to be interrupted mid-flight.

export interface BakedSpring {
  easing: string;
  duration: number;
}

const bakedCache = new Map<string, BakedSpring>();
let linearSupported: boolean | null = null;

function supportsLinearEasing(): boolean {
  if (linearSupported === null) {
    linearSupported =
      typeof CSS !== "undefined" &&
      typeof CSS.supports === "function" &&
      CSS.supports("transition-timing-function", "linear(0, 0.5 50%, 1)");
  }
  return linearSupported;
}

/**
 * Samples a 0 → 1 spring until it settles and returns a CSS `linear()` easing
 * with the matching duration in milliseconds. Browsers without `linear()`
 * fall back to the house ease-out curve.
 */
export function bake(config: SpringConfig): BakedSpring {
  const key = `${config.response}:${config.dampingFraction}`;
  const cached = bakedCache.get(key);
  if (cached) return cached;

  const step = 1 / 120;
  const samples: number[] = [0];
  let x = 0;
  let v = 0;
  let t = 0;
  while (t < 3) {
    [x, v] = solveSpring(x, v, 1, config, step);
    t += step;
    samples.push(x);
    if (Math.abs(1 - x) < 0.001 && Math.abs(v) < 0.01) break;
  }
  samples[samples.length - 1] = 1;
  const duration = Math.round(t * 1000);

  let easing = "cubic-bezier(0.2, 0, 0, 1)";
  if (supportsLinearEasing()) {
    // Keep roughly one point per 1/60 s; linear() interpolates between them.
    const stride = 2;
    const points: string[] = [];
    for (let i = 0; i < samples.length; i += stride) points.push(samples[i].toFixed(4));
    if ((samples.length - 1) % stride !== 0) points.push("1");
    easing = `linear(${points.join(", ")})`;
  }
  const baked = { easing, duration };
  bakedCache.set(key, baked);
  return baked;
}

/**
 * The iOS rubber band: displacement grows ever more slowly past an edge.
 * `dimension` is the size of the scroll viewport; 0.55 is UIScrollView's
 * constant.
 */
export function rubberBand(offset: number, dimension: number, constant = 0.55): number {
  if (offset <= 0) return 0;
  return (1 - 1 / ((offset * constant) / dimension + 1)) * dimension;
}

/** The inverse of `rubberBand`: how far the finger travelled for a damped offset. */
export function rubberBandInverse(damped: number, dimension: number, constant = 0.55): number {
  if (damped <= 0) return 0;
  const ratio = Math.min(damped / dimension, 0.999);
  return ((1 / (1 - ratio) - 1) * dimension) / constant;
}

export const clamp = (value: number, min: number, max: number) =>
  Math.min(max, Math.max(min, value));

export const lerp = (from: number, to: number, t: number) => from + (to - from) * t;
