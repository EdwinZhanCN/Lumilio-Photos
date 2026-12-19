import { describe, expect, test as it } from "nsh/test";
import { acquireSlot, createSemaphore, createUploadControl } from "./control";

const tick = () => new Promise<void>((resolve) => setTimeout(resolve, 0));

describe("createUploadControl", () => {
  it("lets work through while it is not paused", async () => {
    const control = createUploadControl();
    await control.waitIfPaused();
    expect(control.paused).toBe(false);
  });

  it("holds work while paused and releases it on resume", async () => {
    const control = createUploadControl();
    control.pause();
    let released = false;
    const waiting = control.waitIfPaused().then(() => {
      released = true;
    });
    await tick();
    expect(released).toBe(false);
    expect(control.paused).toBe(true);

    control.resume();
    await waiting;
    expect(released).toBe(true);
    expect(control.paused).toBe(false);
  });

  it("releases paused work and aborts the signal on stop", async () => {
    const control = createUploadControl();
    control.pause();
    const waiting = control.waitIfPaused();
    control.stop();
    await waiting;
    expect(control.signal.aborted).toBe(true);
    await control.waitIfPaused();
  });
});

describe("createSemaphore", () => {
  it("lets `limit` holders in and the next one when a slot frees", async () => {
    const slots = createSemaphore(1);
    await slots.acquire();
    let second = false;
    const waiting = slots.acquire().then(() => {
      second = true;
    });
    await tick();
    expect(second).toBe(false);
    slots.release();
    await waiting;
    expect(second).toBe(true);
  });
});

describe("acquireSlot", () => {
  it("holds a request while paused and lets it go on resume", async () => {
    const control = createUploadControl();
    const slots = createSemaphore(1);
    control.pause();
    let got: boolean | null = null;
    const waiting = acquireSlot(control, slots).then((value) => {
      got = value;
    });
    await tick();
    expect(got).toBe(null);
    control.resume();
    await waiting;
    expect(got).toBe(true);
  });

  it("gives back a slot that frees while paused, until resumed", async () => {
    const control = createUploadControl();
    const slots = createSemaphore(1);
    await slots.acquire();
    let got: boolean | null = null;
    const waiting = acquireSlot(control, slots).then((value) => {
      got = value;
    });
    await tick();
    // Paused while it waits for the slot: the freed slot is not kept.
    control.pause();
    slots.release();
    await tick();
    expect(got).toBe(null);
    control.resume();
    await waiting;
    expect(got).toBe(true);
  });

  it("gives up, holding nothing, once stopped", async () => {
    const control = createUploadControl();
    const slots = createSemaphore(1);
    control.pause();
    const waiting = acquireSlot(control, slots);
    control.stop();
    expect(await waiting).toBe(false);
    // The slot is still free for anyone else.
    let free = false;
    await slots.acquire().then(() => {
      free = true;
    });
    expect(free).toBe(true);
  });
});
