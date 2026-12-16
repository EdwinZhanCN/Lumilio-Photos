// The upload job and dialog (web/'s UploadContext): one job at a time, its
// per-file progress (summarized by web/'s job-summary model), and Stop.
import { signal } from "nsh";
import type { PickedFile } from "../../platform/files";
import { onFilesDropped, releaseFiles } from "../../platform/files";
import { readPreference, writePreference } from "../../platform/storage";
import { toast } from "../../lib/toast";
import { t } from "nsh/i18n";
import { partitionFiles } from "./model/intake";
import { runUpload } from "./process";
import type { FileUploadProgress } from "./types";

export const dialogOpen = signal(false);

export interface UploadJob {
  progress: FileUploadProgress[];
  running: boolean;
  startedAt: number;
  finishedAt?: number;
}
export const job = signal<UploadJob | null>(null);
let controller: AbortController | null = null;

/** The Repository used last (web/'s working Repository): drops go there. */
export const lastRepositoryId = signal<string | null>(null);
void readPreference<string | null>("uploadRepositoryId", null).then((id) => lastRepositoryId.set(id));

export function startUpload(files: PickedFile[], repositoryId?: string): void {
  if (repositoryId && repositoryId !== lastRepositoryId()) {
    lastRepositoryId.set(repositoryId);
    void writePreference("uploadRepositoryId", repositoryId);
  }
  controller = new AbortController();
  const progress: FileUploadProgress[] = files.map((file, index) => ({
    fileName: file.name,
    size: file.size,
    progress: 0,
    status: "pending",
    sessionId: String(index),
    isChunked: false,
  }));
  job.set({ progress, running: true, startedAt: Date.now() });
  void runUpload(files, {
    repositoryId,
    signal: controller.signal,
    onProgress: (index, update) => {
      const current = job();
      if (!current) return;
      const next = current.progress.slice();
      next[index] = { ...next[index], ...update };
      job.set({ ...current, progress: next });
    },
  })
    .catch(() => null)
    .finally(() => {
      const current = job();
      if (current) {
        // Files never answered for are not sent (Stop).
        const progress = current.progress.map((item) => (item.status === "pending" || item.status === "uploading" ? { ...item, status: "stopped" as const } : item));
        job.set({ ...current, progress, running: false, finishedAt: Date.now() });
      }
      void releaseFiles(files);
      controller = null;
    });
}

export function stopUpload(): void {
  controller?.abort();
}

export function dismissJob(): void {
  if (!job()?.running) job.set(null);
}

/**
 * Files dropped anywhere in the app upload to the Repository used last
 * (web/'s drop flow); unsupported formats are left out. Returns the
 * unsubscribe.
 */
export function listenForDrops(): () => void {
  return onFilesDropped((dropped) => {
    const { accepted, rejected } = partitionFiles(dropped);
    void releaseFiles(rejected);
    if (accepted.length === 0) {
      toast(t("upload.dialog.noneSupported"), { tone: "danger" });
      return;
    }
    if (job()?.running) {
      void releaseFiles(accepted);
      return;
    }
    startUpload(accepted, lastRepositoryId() ?? undefined);
  });
}
