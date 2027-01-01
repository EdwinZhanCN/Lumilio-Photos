// Repeated reads (the Server's health, processing): again a while after each
// has settled, and at once when the computer wakes or its network comes back,
// when what they said last is out of date. nsh reports a wake on macOS and
// Windows, and the network on macOS and the web.
import { effect, network, untracked, wakeCount } from "nsh";

/** Runs `listener` at each wake and each time the network comes back, for as long as the calling component lives. */
export function onWake(listener: () => void): void {
  let wakes = untracked(wakeCount);
  let online = untracked(network).online;
  effect(() => {
    const woke = wakes !== wakeCount();
    const back = !online && network().online;
    wakes = wakeCount();
    online = network().online;
    if (woke || back) untracked(listener);
  });
}

/**
 * Calls `read` now and `ms()` after each call settles, until the returned stop
 * is called. While `shown` is false it reads nothing, and then reads at once.
 * Call from a component body: what the calls read does not make the body run
 * again.
 */
export function repeat(ms: () => number, read: () => Promise<unknown>, shown: () => boolean = () => true): () => void {
  let state: "reading" | "waiting" | "hidden" | "stopped" = "waiting";
  let stale = false;
  let timer: ReturnType<typeof setTimeout> | undefined;
  const tick = () => {
    clearTimeout(timer);
    if (!shown()) {
      state = "hidden";
      return;
    }
    state = "reading";
    stale = false;
    void read()
      .catch(() => undefined)
      .then(() => {
        if (state === "stopped") return;
        state = "waiting";
        // The computer woke during the read, which may have begun before.
        if (stale) tick();
        else timer = setTimeout(tick, ms());
      });
  };
  untracked(tick);
  effect(() => {
    if (shown() && state === "hidden") untracked(tick);
  });
  onWake(() => {
    if (state === "reading") stale = true;
    else if (state === "waiting") tick();
  });
  return () => {
    state = "stopped";
    clearTimeout(timer);
  };
}
