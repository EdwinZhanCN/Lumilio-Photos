/**
 * A scalar that eases toward a target over a fixed time. It reports when it is
 * still moving, so the engine asks for another frame only then.
 */
export class Tween {
  private from: number;
  private to: number;
  private start = 0;

  constructor(
    value: number,
    private readonly durationMs: number,
  ) {
    this.from = value;
    this.to = value;
  }

  setTarget(target: number, now: number): void {
    if (target === this.to) return;
    this.from = this.valueAt(now);
    this.to = target;
    this.start = now;
  }

  /** Jump without easing (reduced motion, first paint). */
  snap(target: number): void {
    this.from = target;
    this.to = target;
  }

  valueAt(now: number): number {
    if (this.durationMs <= 0 || this.from === this.to) return this.to;
    const t = Math.min(1, Math.max(0, (now - this.start) / this.durationMs));
    const eased = 1 - Math.pow(1 - t, 3);
    return this.from + (this.to - this.from) * eased;
  }

  settled(now: number): boolean {
    return this.durationMs <= 0 || this.from === this.to || now - this.start >= this.durationMs;
  }
}
