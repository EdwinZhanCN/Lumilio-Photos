import type { components } from "@/lib/http-commons/schema.d.ts";

type Schemas = components["schemas"];

export type UploadResponse = Schemas["UploadResponseDTO"];
export type BatchUploadResponse = Schemas["BatchUploadResponseDTO"];
export type BatchUploadResult = Schemas["BatchUploadResultDTO"];
export type UploadPrecheckFile = Schemas["UploadPrecheckFileDTO"];
export type UploadPrecheckResponse = Schemas["UploadPrecheckResponseDTO"];
export type UploadPrecheckResult = Schemas["UploadPrecheckResultDTO"];
export type UploadConfigResponse = Schemas["UploadConfigResponseDTO"];
export type UploadProgressResponse = Schemas["UploadProgressResponseDTO"];
export type SessionProgress = Schemas["SessionProgressDTO"];

export type UploadProgressEvent = {
  loaded: number;
  total: number;
  percent: number;
};

export interface UploadOptions {
  onUploadProgress?: (progress: UploadProgressEvent) => void;
  signal?: AbortSignal;
}

export interface BatchUploadFile {
  file: Blob;
  fileName?: string;
  sessionId: string;
  isChunk?: boolean;
  chunkIndex?: number;
  totalChunks?: number;
}

export interface BatchUploadOptions extends UploadOptions {
  contentHash?: string;
}

export interface ChunkedUploadOptions {
  maxConcurrent?: number;
  chunkSize?: number;
}

export interface UploadSessionState {
  session_id: string;
  status: string;
  total_chunks: number;
  received_chunks: number[];
  bytes_received: number;
  receipt_id?: string;
}
