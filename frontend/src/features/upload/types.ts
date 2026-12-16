// web/'s upload process types the model reads (modules/process/types.ts).
export type FileUploadStatus = "pending" | "uploading" | "processing" | "completed" | "duplicate" | "failed" | "stopped";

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

/** What the intake model reads of a file: a DOM File or a picked file. */
export interface FileLike {
  name: string;
  size: number;
  type: string;
}
