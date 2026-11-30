import { describe, expect, it } from "vite-plus/test";
import {
  ArrivalScheduler,
  easeOutCubic,
  FADE_MS,
  FLIGHT_MS,
  flightPose,
  MAX_ANIMATED,
  STAGGER_MS,
} from "./arrivals";

describe("ArrivalScheduler", () => {
  it("starts each arrival a beat after the previous and lands it after a flight", () => {
    const scheduler = new ArrivalScheduler();
    scheduler.enqueue(["a", "b", "c"], 1000);

    let step = scheduler.step(1000);
    expect(step.flying.map((f) => f.id)).toEqual(["a"]);
    expect(step.landed).toEqual([]);

    step = scheduler.step(1000 + STAGGER_MS);
    expect(step.flying.map((f) => f.id)).toEqual(["a", "b"]);

    step = scheduler.step(1000 + FLIGHT_MS);
    expect(step.landed).toEqual(["a"]);
    expect(step.flying.map((f) => f.id)).toEqual(["b", "c"]);
    expect(step.active).toBe(true);
  });

  it("reports a landing once and is idle when everything has landed", () => {
    const scheduler = new ArrivalScheduler();
    scheduler.enqueue(["a"], 0);
    expect(scheduler.step(FLIGHT_MS).landed).toEqual(["a"]);
    const after = scheduler.step(FLIGHT_MS + 16);
    expect(after.landed).toEqual([]);
    expect(after.flying).toEqual([]);
    expect(after.active).toBe(false);
  });

  it("queues behind a flight that is still waiting to start", () => {
    const scheduler = new ArrivalScheduler();
    scheduler.enqueue(["a", "b"], 0);
    scheduler.enqueue(["c"], 10);
    const step = scheduler.step(2 * STAGGER_MS);
    expect(step.flying.map((f) => f.id)).toEqual(["a", "b", "c"]);
  });

  it("places a burst past its limit at once instead of queueing minutes of animation", () => {
    const scheduler = new ArrivalScheduler();
    const ids = Array.from({ length: MAX_ANIMATED + 25 }, (_, i) => `id-${i}`);
    const { instant } = scheduler.enqueue(ids, 0);
    expect(instant).toEqual(ids.slice(MAX_ANIMATED));
    expect(scheduler.pending).toBe(MAX_ANIMATED);
    // The whole queue is over within a bounded time.
    const last = scheduler.step(MAX_ANIMATED * STAGGER_MS + FLIGHT_MS);
    expect(last.active).toBe(false);
  });

  it("under reduced motion is a short fade with no stagger", () => {
    const scheduler = new ArrivalScheduler({ reducedMotion: true });
    scheduler.enqueue(["a", "b"], 0);
    const step = scheduler.step(FADE_MS / 2);
    expect(step.flying.map((f) => f.id)).toEqual(["a", "b"]);
    expect(step.flying[0].progress).toBeCloseTo(0.5);
    expect(scheduler.step(FADE_MS).landed).toEqual(["a", "b"]);
  });

  it("knows which arrivals have left their waiting point", () => {
    const scheduler = new ArrivalScheduler();
    scheduler.enqueue(["a", "b"], 0);
    expect(scheduler.hasStarted("a", 0)).toBe(true);
    expect(scheduler.hasStarted("b", 0)).toBe(false);
    expect(scheduler.hasStarted("b", STAGGER_MS)).toBe(true);
  });
});

describe("flightPose", () => {
  const from = { x: 100, y: 600 };
  const to = { x: 300, y: 200 };

  it("starts at the waiting point as a point of colour and ends at its place as a picture", () => {
    const start = flightPose(from, to, 0);
    expect(start).toMatchObject({ x: 100, y: 600, size: 0, picture: 0 });
    const end = flightPose(from, to, 1);
    expect(end.x).toBeCloseTo(300);
    expect(end.y).toBeCloseTo(200);
    expect(end.size).toBe(1);
    expect(end.picture).toBe(1);
  });

  it("comes up into the picture only in the second half of the flight", () => {
    expect(flightPose(from, to, 0.4).picture).toBe(0);
    expect(flightPose(from, to, 0.725).picture).toBeCloseTo(0.5, 1);
  });

  it("rises on an arc and eases out", () => {
    const mid = flightPose(from, to, 0.5);
    const straight = from.y + (to.y - from.y) * easeOutCubic(0.5);
    expect(mid.y).toBeLessThan(straight);
    expect(easeOutCubic(0.5)).toBeGreaterThan(0.5);
  });
});
