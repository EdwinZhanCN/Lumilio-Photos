// web/'s `refetchInterval` for the monitor's reads: read now, then again
// `ms` after each read settles, for as long as the calling component lives.
// A page the Shell keeps hidden (PageActive) reads nothing until it shows
// again, and then reads at once, as it does when the computer wakes.
import { cleanup, effect, untracked } from "nsh";
import { PageActive } from "../../lib/pageActive";
import { onWake } from "../../lib/repeat";

/**
 * Starts polling `read`; the owner's cleanup stops it. Call from a component
 * body: the first read runs untracked, so the signals and props it reads
 * (a page size, the stage it lists) do not make the body run again.
 */
export function poll(ms: number, read: () => Promise<unknown>): void {
  const shown = PageActive();
  let stopped = false;
  let waiting = false;
  let timer: ReturnType<typeof setTimeout> | undefined;
  const tick = () => {
    timer = undefined;
    if (!untracked(shown)) {
      waiting = true;
      return;
    }
    void read()
      .catch(() => undefined)
      .then(() => {
        if (!stopped) timer = setTimeout(tick, ms);
      });
  };
  untracked(tick);
  effect(() => {
    if (shown() && waiting) {
      waiting = false;
      untracked(tick);
    }
  });
  onWake(() => {
    if (timer === undefined) return;
    clearTimeout(timer);
    tick();
  });
  cleanup(() => {
    stopped = true;
    if (timer !== undefined) clearTimeout(timer);
  });
}
