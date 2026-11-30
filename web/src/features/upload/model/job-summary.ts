import type { FileUploadProgress } from "../modules/process/types.ts";

/** What a job has done so far, counted from the per-file progress it reports. */
export interface JobSummary {
  totalFiles: number;
  totalBytes: number;
  /** Files whose bytes reached the Server (including those it is still taking in). */
  sentFiles: number;
  sentBytes: number;
  /** Files the Server already had; they were not sent. */
  skippedFiles: number;
  skippedBytes: number;
  failedFiles: number;
  failedBytes: number;
  /** Files given up on because the person stopped the job. */
  stoppedFiles: number;
  /** Files still to send, with the bytes of them not yet sent. */
  remainingFiles: number;
  remainingBytes: number;
  /** A file being sent now, when one is. */
  currentFileName?: string;
}

export function emptySummary(files: readonly { size: number }[]): JobSummary {
  const totalBytes = files.reduce((sum, file) => sum + file.size, 0);
  return {
    totalFiles: files.length,
    totalBytes,
    sentFiles: 0,
    sentBytes: 0,
    skippedFiles: 0,
    skippedBytes: 0,
    failedFiles: 0,
    failedBytes: 0,
    stoppedFiles: 0,
    remainingFiles: files.length,
    remainingBytes: totalBytes,
  };
}

/** Count the per-file progress of one job. */
export function summarizeProgress(
  progress: readonly FileUploadProgress[],
  fallback: JobSummary,
): JobSummary {
  if (progress.length === 0) return fallback;
  const summary = { ...emptySummary([]) };
  for (const item of progress) {
    summary.totalFiles += 1;
    summary.totalBytes += item.size;
    switch (item.status) {
      case "completed":
      case "processing":
        summary.sentFiles += 1;
        summary.sentBytes += item.size;
        break;
      case "duplicate":
        summary.skippedFiles += 1;
        summary.skippedBytes += item.size;
        break;
      case "failed":
        summary.failedFiles += 1;
        summary.failedBytes += item.size;
        break;
      case "stopped":
        summary.stoppedFiles += 1;
        break;
      case "uploading": {
        const sent = (item.size * Math.min(100, Math.max(0, item.progress))) / 100;
        summary.sentBytes += sent;
        summary.remainingFiles += 1;
        summary.remainingBytes += item.size - sent;
        summary.currentFileName ??= item.fileName;
        break;
      }
      case "pending":
        summary.remainingFiles += 1;
        summary.remainingBytes += item.size;
        break;
    }
  }
  return summary;
}

/** How much of the job is resolved, 0 to 1: sent, skipped, or failed. */
export function completionFraction(summary: JobSummary): number {
  const resolvedBytes = summary.sentBytes + summary.skippedBytes + summary.failedBytes;
  if (summary.totalBytes > 0) return Math.min(1, resolvedBytes / summary.totalBytes);
  if (summary.totalFiles === 0) return 0;
  const resolvedFiles = summary.sentFiles + summary.skippedFiles + summary.failedFiles;
  return Math.min(1, resolvedFiles / summary.totalFiles);
}

/** Whole percent complete; never reads 100 until everything is resolved. */
export function percentComplete(summary: JobSummary): number {
  return Math.floor(completionFraction(summary) * 100);
}
