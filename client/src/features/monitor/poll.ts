// web/'s `refetchInterval` for the monitor's reads: read now, then again
// `ms` after each read settles, for as long as the calling component lives.
// A page the Shell keeps hidden (PageActive) reads nothing until it shows
// again, and then reads at once, as it does when the computer wakes.
import { cleanup } from "nsh";
import { PageActive } from "../../lib/pageActive";
import { repeat } from "../../lib/repeat";

/**
 * Starts polling `read`; the owner's cleanup stops it. Call from a component
 * body: the signals and props `read` uses (a page size, the stage it lists)
 * do not make the body run again.
 */
export function poll(ms: number, read: () => Promise<unknown>): void {
  cleanup(repeat(() => ms, read, PageActive()));
}
