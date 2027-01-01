import { signal } from "nsh";
import { expect, test } from "nsh/test";
import { noteTransfers, transferring } from "./transfers";

test("anything under way counts", () => {
  const upload = signal(false);
  const download = signal(false);
  noteTransfers(upload);
  noteTransfers(download);
  expect(transferring()).toBe(false);
  download.set(true);
  expect(transferring()).toBe(true);
  download.set(false);
  expect(transferring()).toBe(false);
});
