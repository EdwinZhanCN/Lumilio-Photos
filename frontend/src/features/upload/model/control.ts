/**
 * How a running job is paused and stopped (web/'s createUploadControl), and
 * the slots its requests share (web/'s createSemaphore). Pausing holds every
 * request not yet sent at its gate; the ones in flight finish. Resuming lets
 * the held ones go on, in order. Stopping aborts the requests in flight and
 * releases the held ones, which then see `signal.aborted` and give up.
 */
export interface UploadControl {
  signal: AbortSignal;
  /** Resolves at once when not paused, otherwise when resumed or stopped. */
  waitIfPaused: () => Promise<void>;
  pause: () => void;
  resume: () => void;
  stop: () => void;
  readonly paused: boolean;
}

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

export interface Semaphore {
  acquire: () => Promise<void>;
  release: () => void;
}

/** At most `limit` holders at once; the others wait in the order they asked. */
export function createSemaphore(limit: number): Semaphore {
  let available = Math.max(1, Math.floor(limit));
  const queue: Array<() => void> = [];
  return {
    async acquire() {
      if (available > 0) {
        available -= 1;
        return;
      }
      await new Promise<void>((resolve) => queue.push(resolve));
    },
    release() {
      const next = queue.shift();
      if (next) next();
      else available += 1;
    },
  };
}

/**
 * A slot for one request: waits while the job is paused, then for a free
 * slot, and looks at the gate again once it has one (a pause that came while
 * it waited holds it). Resolves `false`, holding nothing, once the job is
 * stopped; `true` holding a slot the caller releases.
 */
export async function acquireSlot(control: UploadControl, slots: Semaphore): Promise<boolean> {
  for (;;) {
    await control.waitIfPaused();
    if (control.signal.aborted) return false;
    await slots.acquire();
    if (control.signal.aborted) {
      slots.release();
      return false;
    }
    if (!control.paused) return true;
    slots.release();
  }
}
