import type { FileLike } from "../types";
import { validateFile } from "./validate-file";

export interface IntakeResult<F extends FileLike = FileLike> {
  /** Files with a supported format, in the order they were given. */
  accepted: F[];
  /** Files left out because their format is not supported. */
  rejected: F[];
}

/** Split chosen or dropped files into those the Server can take and those it cannot. */
export function partitionFiles<F extends FileLike>(files: readonly F[]): IntakeResult<F> {
  const accepted: F[] = [];
  const rejected: F[] = [];
  for (const file of files) {
    (validateFile(file).valid ? accepted : rejected).push(file);
  }
  return { accepted, rejected };
}
