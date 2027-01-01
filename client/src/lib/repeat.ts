// Repeated reads (the Server's health, processing): again a while after each
// has settled, and at once when the computer wakes or its network comes back,
// when what they said last is out of date.
import { effect, network, untracked, wakeCount } from "nsh";

/** Runs `listener` at each wake and each time the network comes back, for as long as the calling component lives. */
export function onWake(listener: () => void): void {
  let wakes = untracked(wakeCount);
  let online = untracked(network).online;
  effect(() => {
    const wasOnline = online;
    const woke = wakes !== wakeCount();
    wakes = wakeCount();
    online = network().online;
    if (woke || (online && !wasOnline)) untracked(listener);
  });
}

/**
 * Calls `read` now and `ms()` after each call settles, until the returned stop
 * is called. Call from a component body: what the first call reads does not
 * make the body run again.
 */
export function repeat(ms: () => number, read: () => Promise<unknown>): () => void {
  let stopped = false;
  let timer: ReturnType<typeof setTimeout> | undefined;
  const tick = () => {
    timer = undefined;
    void read()
      .catch(() => undefined)
      .then(() => {
        if (!stopped) timer = setTimeout(tick, ms());
      });
  };
  untracked(tick);
  onWake(() => {
    if (timer === undefined) return; // a read is under way
    clearTimeout(timer);
    tick();
  });
  return () => {
    stopped = true;
    if (timer !== undefined) clearTimeout(timer);
  };
}
