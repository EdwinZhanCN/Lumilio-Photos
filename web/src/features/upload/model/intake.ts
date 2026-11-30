import { validateFile } from "./validate-file.ts";

export interface IntakeResult {
  /** Files with a supported format, in the order they were given. */
  accepted: File[];
  /** Files left out because their format is not supported. */
  rejected: File[];
}

/** Split chosen or dropped files into those the Server can take and those it cannot. */
export function partitionFiles(files: readonly File[]): IntakeResult {
  const accepted: File[] = [];
  const rejected: File[] = [];
  for (const file of files) {
    (validateFile(file).valid ? accepted : rejected).push(file);
  }
  return { accepted, rejected };
}
