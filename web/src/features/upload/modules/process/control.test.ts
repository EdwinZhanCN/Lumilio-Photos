import { describe, expect, it } from "vite-plus/test";
import { createUploadControl, isAbortError } from "./control.ts";

describe("createUploadControl", () => {
  it("lets work through while it is not paused", async () => {
    const control = createUploadControl();
    await expect(control.waitIfPaused()).resolves.toBeUndefined();
  });

  it("holds work while paused and releases it on resume", async () => {
    const control = createUploadControl();
    control.pause();
    let released = false;
    const waiting = control.waitIfPaused().then(() => {
      released = true;
    });
    await Promise.resolve();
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
    await expect(control.waitIfPaused()).resolves.toBeUndefined();
  });

  it("recognises an abort error", () => {
    expect(isAbortError(new DOMException("Upload aborted", "AbortError"))).toBe(true);
    expect(isAbortError(new Error("nope"))).toBe(false);
  });
});
