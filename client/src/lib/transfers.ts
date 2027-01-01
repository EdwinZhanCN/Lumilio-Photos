// Whether the app itself sends or saves files now: that ends with its Server
// or with the app.
import { signal } from "nsh";

const sources = signal<(() => boolean)[]>([]);

/** Counts what `busy` says, for as long as the app runs. */
export const noteTransfers = (busy: () => boolean): void => sources.set([...sources(), busy]);
/** Whether an upload or a download has not ended, a paused one included. */
export const transferring = (): boolean => sources().some((busy) => busy());
