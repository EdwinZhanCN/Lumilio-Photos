import {
  generateSessionId,
  getResumableSessionId,
  shouldUseChunks,
} from "@/lib/upload/uploadTransport";
import { getOptimalBatchSize, ProcessingPriority } from "@/lib/workers/batchSizing.ts";
import { createUploadTransport } from "./transport.ts";
import type {
  FileUploadSession,
  PlannedFileUploadSession,
  UploadProcessMessages,
  UploadProgressCallbacks,
  UploadRunResult,
  UploadTransportConfig,
} from "./types.ts";
import type { UploadTransportDependencies } from "./transport.ts";

export interface UploadHashResult {
  hash: string;
  index: number;
}

export interface UploadProcessRunnerDependencies
  extends
    UploadProgressCallbacks,
    Omit<UploadTransportDependencies, keyof UploadProgressCallbacks> {
  messages: UploadProcessMessages;
  generateHashCodes: (
    files: FileList | File[],
    onHashReady: (result: UploadHashResult) => void,
  ) => Promise<unknown>;
  initializeFileProgress: (sessions: PlannedFileUploadSession[]) => void;
  /** Marks files that never finished as stopped when the person stops the job. */
  markUnfinishedStopped?: () => void;
  config: UploadTransportConfig;
}

export const runUploadProcess = async (
  files: FileList | File[],
  dependencies: UploadProcessRunnerDependencies,
): Promise<UploadRunResult> => {
  const fileArray = Array.from(files);
  if (fileArray.length === 0) return { results: [], resultSessions: new Map() };

  const plannedSessions: PlannedFileUploadSession[] = fileArray.map((file) => ({
    file,
    // UI progress key stays stable; resumable server session ids are resolved
    // after the content hash is available.
    sessionId: generateSessionId(),
    shouldUseChunks: shouldUseChunks(file),
  }));
  dependencies.initializeFileProgress(plannedSessions);

  const transport = createUploadTransport(dependencies);
  const uploadTasks: Promise<void>[] = [];
  const smallFileBuffer: FileUploadSession[] = [];
  const optimalBatchSize = getOptimalBatchSize(
    "thumbnail",
    fileArray.length,
    ProcessingPriority.CRITICAL,
  );
  const startTime = performance.now();
  let totalBytesHashed = 0;

  try {
    await dependencies.generateHashCodes(files, (hashResult) => {
      const session = plannedSessions[hashResult.index];
      if (!session) return;
      totalBytesHashed += session.file.size;

      const sessionWithHash: FileUploadSession = {
        ...session,
        hash: hashResult.hash,
        uploadSessionId: session.shouldUseChunks
          ? getResumableSessionId(session.file, dependencies.repositoryId, hashResult.hash)
          : undefined,
      };
      if (sessionWithHash.shouldUseChunks) {
        uploadTasks.push(transport.uploadChunked(sessionWithHash));
        return;
      }

      smallFileBuffer.push(sessionWithHash);
      if (smallFileBuffer.length >= optimalBatchSize) {
        uploadTasks.push(transport.uploadBatch([...smallFileBuffer]));
        smallFileBuffer.length = 0;
      }
    });

    if (import.meta.env.DEV) {
      const durationSeconds = Math.max((performance.now() - startTime) / 1000, Number.EPSILON);
      const sizeInMegabytes = totalBytesHashed / (1024 * 1024);
      console.debug(
        `[Hash Metrics] Processed ${fileArray.length} files (${sizeInMegabytes.toFixed(2)} MB) in ${durationSeconds.toFixed(2)}s. Average speed: ${(sizeInMegabytes / durationSeconds).toFixed(2)} MB/s`,
      );
    }

    if (smallFileBuffer.length > 0) {
      uploadTasks.push(transport.uploadBatch([...smallFileBuffer]));
    }

    await Promise.all(uploadTasks);
    if (dependencies.control?.signal.aborted) {
      dependencies.markUnfinishedStopped?.();
      return transport.getResult();
    }
    await transport.waitForMaterialization();
    return transport.getResult();
  } catch (error) {
    await Promise.allSettled(uploadTasks);
    if (dependencies.control?.signal.aborted) {
      // Stopping cancels hashing, which rejects; that is the person's choice, not a failure.
      dependencies.markUnfinishedStopped?.();
      return transport.getResult();
    }
    const message = dependencies.localizeProblem(error, dependencies.messages.processFailed);
    plannedSessions.forEach((session) =>
      dependencies.updateFileProgress(session.sessionId, {
        status: "failed",
        error: message,
      }),
    );
    throw error;
  }
};
