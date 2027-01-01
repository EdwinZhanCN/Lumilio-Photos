import { expect, test } from "nsh/test";
import { finishedNotice } from "./copy";
import { emptySummary } from "./model/job-summary";

const ended = (sentFiles: number, failedFiles: number, stopped = false) => finishedNotice({ summary: { ...emptySummary([]), sentFiles, failedFiles }, stopped, elapsedMs: 2000 });

test("a notification leads with what became of the files", () => {
  expect(ended(2, 0)).toEqual({ title: "2 files uploaded in 2 seconds.", body: undefined });
  expect(ended(2, 1)).toEqual({ title: "2 files uploaded in 2 seconds.", body: "1 file failed." });
  expect(ended(0, 3)).toEqual({ title: "3 files were not sent.", body: undefined });
  expect(ended(0, 0)?.title).toBe("No files needed uploading.");
});

test("a job the user stopped sends none", () => {
  expect(ended(1, 0, true)).toBeNull();
});
