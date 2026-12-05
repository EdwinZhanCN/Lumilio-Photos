import type { UploadControl } from "./types.ts";

/** True for the error a stopped request rejects with. */
export const isAbortError = (error: unknown): boolean =>
  error instanceof DOMException && error.name === "AbortError";

/** One pause gate and one abort signal for a single upload job. */
export function createUploadControl(): UploadControl {
  const controller = new AbortController();
  let paused = false;
  let waiters: Array<() => void> = [];

  const release = () => {
    const pending = waiters;
    waiters = [];
    pending.forEach((resolve) => resolve());
  };

  controller.signal.addEventListener("abort", release);

  return {
    signal: controller.signal,
    get paused() {
      return paused;
    },
    waitIfPaused: () => {
      if (!paused || controller.signal.aborted) return Promise.resolve();
      return new Promise<void>((resolve) => waiters.push(resolve));
    },
    pause: () => {
      paused = true;
    },
    resume: () => {
      paused = false;
      release();
    },
    stop: () => {
      controller.abort();
    },
  };
}
