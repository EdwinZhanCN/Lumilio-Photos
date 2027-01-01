import { expect, test } from "nsh/test";
import { unlessAborted } from "./auth";

const after = (ms: number) => new Promise<string>((resolve) => setTimeout(() => resolve("answer"), ms));

test("a request times out, but not while the system keeps the sign-in", async () => {
  await expect(
    unlessAborted(
      AbortSignal.timeout(10),
      () => false,
      () => after(100),
    ),
  ).rejects.toThrow();
  expect(
    await unlessAborted(
      AbortSignal.timeout(10),
      () => true,
      () => after(100),
    ),
  ).toBe("answer");
});

test("an abort that is no timeout ends the wait at once, whatever the system does", async () => {
  const abort = new AbortController();
  const waiting = unlessAborted(
    abort.signal,
    () => true,
    () => after(1000),
  );
  abort.abort(new Error("superseded"));
  await expect(waiting).rejects.toThrow("superseded");
});
