import type { BatchUploadResult } from "@/lib/upload/types";

export type UploadProcessResult = BatchUploadResult & { localError?: string };

export interface FailedFile {
  name: string;
  error: string;
  file: File;
}

export interface ProcessResults {
  uploaded: string[];
  duplicates: string[];
  failed: FailedFile[];
}

export interface ProcessFilesOptions {
  /** Destination for this run; defaults to the working Repository. */
  repositoryId?: string;
  /** Pause gate and abort signal for this run. */
  control?: UploadControl;
}

export type ProcessFilesFn = (
  files: FileList | File[],
  options?: ProcessFilesOptions,
) => Promise<ProcessResults>;

export type FileUploadStatus =
  | "pending"
  | "uploading"
  | "processing"
  | "completed"
  | "duplicate"
  | "failed"
  | "stopped";

export interface FileUploadProgress {
  fileName: string;
  /** Size of the file in bytes, so progress can be totalled in bytes. */
  size: number;
  progress: number;
  status: FileUploadStatus;
  sessionId: string;
  isChunked: boolean;
  error?: string;
}

export interface PlannedFileUploadSession {
  file: File;
  sessionId: string;
  shouldUseChunks: boolean;
}

export interface FileUploadSession extends PlannedFileUploadSession {
  hash: string;
  /** Server/chunk session id; may differ from UI sessionId for resumable uploads. */
  uploadSessionId?: string;
}

export interface UploadTransportConfig {
  maxConcurrentUploads: number;
  chunkConcurrency: number;
  chunkSize: number;
}

export interface UploadProcessMessages {
  noResult: string;
  processFailed: string;
  uploadFailed: string;
}

export interface UploadProgressCallbacks {
  updateFileProgress: (sessionId: string, updates: Partial<FileUploadProgress>) => void;
  setUploadProgress: (progress: number) => void;
}

/**
 * How a running job is paused and stopped. Pausing stops new files from
 * starting; transfers already under way finish. Stopping also aborts the
 * batch requests in flight. A chunked transfer cannot be aborted mid-file
 * today, so it finishes its current file.
 */
export interface UploadControl {
  signal: AbortSignal;
  /** Resolves at once when not paused, otherwise when resumed or stopped. */
  waitIfPaused: () => Promise<void>;
  pause: () => void;
  resume: () => void;
  stop: () => void;
  readonly paused: boolean;
}

export interface UploadRunResult {
  results: UploadProcessResult[];
  resultSessions: Map<UploadProcessResult, FileUploadSession>;
}
