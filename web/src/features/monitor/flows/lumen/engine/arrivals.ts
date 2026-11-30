/** An arrival flies for this long (the design says about 700 ms). */
export const FLIGHT_MS = 700;
/** The next arrival starts this long after the previous one. */
export const STAGGER_MS = 120;
/** Under reduced motion an arrival is an opacity change of this length. */
export const FADE_MS = 180;
/** The accent ring that marks a landing lasts this long. */
export const RING_MS = 420;
/** More arrivals than this at once are placed without flying. */
export const MAX_ANIMATED = 60;

export interface ArrivalOptions {
  flightMs?: number;
  staggerMs?: number;
  maxAnimated?: number;
  /** Reduced motion: no flight, a short fade. */
  reducedMotion?: boolean;
}

export interface Flight {
  id: string;
  /** 0 when the flight begins, 1 when the asset has landed. */
  progress: number;
}

export interface ArrivalStep {
  flying: Flight[];
  /** Ids that landed since the previous step, each reported once. */
  landed: string[];
  /** Another step is needed: something is queued or in flight. */
  active: boolean;
}

interface Entry {
  id: string;
  start: number;
}

/**
 * Schedules arrivals: each finished inference starts a flight a beat after the
 * previous one and lands after `flightMs`. A burst longer than `maxAnimated`
 * is placed at once instead of queueing minutes of animation. Time is
 * injected, so the schedule is a pure function of `now`.
 */
export class ArrivalScheduler {
  private entries: Entry[] = [];
  private lastStart = -Infinity;
  private readonly flightMs: number;
  private readonly staggerMs: number;
  private readonly maxAnimated: number;
  readonly reducedMotion: boolean;

  constructor(options: ArrivalOptions = {}) {
    this.reducedMotion = options.reducedMotion ?? false;
    this.flightMs = this.reducedMotion ? FADE_MS : (options.flightMs ?? FLIGHT_MS);
    this.staggerMs = this.reducedMotion ? 0 : (options.staggerMs ?? STAGGER_MS);
    this.maxAnimated = options.maxAnimated ?? MAX_ANIMATED;
  }

  /** Queue arrivals; returns the ids to place immediately because the queue is full. */
  enqueue(ids: readonly string[], now: number): { instant: string[] } {
    const instant: string[] = [];
    for (const id of ids) {
      if (this.entries.length >= this.maxAnimated) {
        instant.push(id);
        continue;
      }
      const start = Math.max(now, this.lastStart + this.staggerMs);
      this.lastStart = start;
      this.entries.push({ id, start });
    }
    return { instant };
  }

  /** Where every queued arrival is at `now`. */
  step(now: number): ArrivalStep {
    const flying: Flight[] = [];
    const landed: string[] = [];
    const remaining: Entry[] = [];
    for (const entry of this.entries) {
      const progress = (now - entry.start) / this.flightMs;
      if (progress >= 1) {
        landed.push(entry.id);
        continue;
      }
      remaining.push(entry);
      if (progress >= 0) flying.push({ id: entry.id, progress });
    }
    this.entries = remaining;
    return { flying, landed, active: remaining.length > 0 };
  }

  /** The ids waiting for their start or in flight. */
  get pending(): number {
    return this.entries.length;
  }

  /** Whether `id` has left its waiting point (its flight has begun). */
  hasStarted(id: string, now: number): boolean {
    const entry = this.entries.find((candidate) => candidate.id === id);
    return entry ? now >= entry.start : false;
  }

  clear(): void {
    this.entries = [];
    this.lastStart = -Infinity;
  }
}

export function easeOutCubic(t: number): number {
  return 1 - Math.pow(1 - Math.min(1, Math.max(0, t)), 3);
}

/** Where a flying asset is between its waiting point and its place, and how far it has come up into a picture. */
export function flightPose(
  from: { x: number; y: number },
  to: { x: number; y: number },
  progress: number,
  arc = 46,
): { x: number; y: number; size: number; picture: number } {
  const e = easeOutCubic(progress);
  return {
    x: from.x + (to.x - from.x) * e,
    y: from.y + (to.y - from.y) * e - Math.sin(Math.PI * e) * arc,
    size: e,
    picture: Math.min(1, Math.max(0, (progress - 0.45) / 0.55)),
  };
}
