import { createContext } from "react";
import type { FileUploadProgress } from "../modules/process/useUploadProcess";
import type { UploadJob } from "./jobs.ts";

export interface StartUploadOptions {
  /** Destination Repository; defaults to the one used last (the working Repository). */
  repositoryId?: string;
}

/**
 * The value provided by the UploadContext.
 *
 * Jobs are run one after another; every job, running or finished, stays in
 * `jobs` until it is dismissed so the tray can hold them all.
 */
export interface UploadContextValue {
  jobs: UploadJob[];
  /** Starts at once: no confirmation. A job that cannot start is kept as blocked. */
  startUpload: (files: File[], options?: StartUploadOptions) => void;
  /** Stops sending new files; files already being sent finish. */
  pauseJob: (id: string) => void;
  resumeJob: (id: string) => void;
  stopJob: (id: string) => void;
  /** Sends the failed files of a finished job again, or retries a blocked one. */
  retryJob: (id: string) => void;
  /** Removes a finished or blocked job from the tray. */
  dismissJob: (id: string) => void;

  dialogOpen: boolean;
  openDialog: () => void;
  closeDialog: () => void;

  /** @deprecated Kept until the shell stops reading it; always empty. */
  state: { files: File[]; previews: string[]; isDragging: boolean };
  /** @deprecated Per-file progress of the job being sent; read `jobs` instead. */
  fileProgress: FileUploadProgress[];
  /** @deprecated True while a job is being sent; read `jobs` instead. */
  isProcessing: boolean;
}

export const UploadContext = createContext<UploadContextValue | undefined>(undefined);
