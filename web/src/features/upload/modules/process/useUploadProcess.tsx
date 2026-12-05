import { useCallback, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { useMessage } from "@/features/notifications";
import { useWorkingRepository } from "@/features/repositories";
import { useI18n } from "@/lib/i18n";
import { localizeAPIProblem } from "@/lib/http-commons/problem";
import { useGenerateHashcode } from "./useGenerateHashcode.ts";
import type { HashcodeProgress } from "./useGenerateHashcode.ts";
import { useBatchUploadMutation, useChunkedUploadMutation } from "../../api/useUploadMutations.ts";
import { useUploadConfig } from "../../api/useUploadQueries.ts";
import { resolveUploadTransportConfig } from "./config.ts";
import { useUploadProgressState } from "./progress.ts";
import { isDuplicateResult, summarizeUploadResults } from "./results.ts";
import { runUploadProcess } from "./runner.ts";
import type { FileUploadProgress, ProcessFilesFn, ProcessResults, UploadControl } from "./types.ts";

export type { FileUploadProgress } from "./types.ts";

export interface useUploadProcessReturn {
  processFiles: ProcessFilesFn;
  isUploading: boolean;
  isGeneratingHashCodes: boolean;
  resetStatus: () => void;
  uploadProgress: number;
  hashcodeProgress: HashcodeProgress | null;
  fileProgress: FileUploadProgress[];
  /** Cancels hashing in progress; used when a job is stopped. */
  cancelHashing: () => void;
}

/**
 * React adapter for the upload process. The transport and hashing pipeline live
 * in separate modules so this hook only owns UI state, app services, and notices.
 */
export function useUploadProcess(): useUploadProcessReturn {
  const queryClient = useQueryClient();
  const showMessage = useMessage();
  const { t } = useI18n();
  const { scopedRepositoryId } = useWorkingRepository();
  const [isUploading, setIsUploading] = useState(false);
  const {
    uploadProgress,
    fileProgress,
    setUploadProgress,
    initializeFileProgress,
    updateFileProgress,
    markUnfinishedStopped,
    reset: resetProgress,
  } = useUploadProgressState();
  const { mutateAsync: batchUpload } = useBatchUploadMutation();
  const { mutateAsync: chunkedUpload } = useChunkedUploadMutation();
  const uploadConfigQuery = useUploadConfig();
  const {
    generateHashCodes,
    isGenerating: isGeneratingHashCodes,
    progress: hashcodeProgress,
    cancelGeneration,
  } = useGenerateHashcode();

  const invalidateAssetQueries = useCallback(() => {
    return queryClient.resetQueries({
      predicate: (query) => {
        const key = query.queryKey;
        if (!Array.isArray(key)) return false;
        const path = key[1];
        return path === "/api/v1/assets/list" || path === "/api/v1/assets/search";
      },
    });
  }, [queryClient]);

  const processFiles = useCallback<ProcessFilesFn>(
    async (files, options) => {
      const repositoryId = options?.repositoryId ?? scopedRepositoryId;
      const control: UploadControl | undefined = options?.control;
      const fileArray = Array.from(files);
      if (fileArray.length === 0) return { uploaded: [], duplicates: [], failed: [] };

      setIsUploading(true);
      const messages = {
        noResult: t("upload.UploadProcess.noResult"),
        processFailed: t("upload.UploadProcess.processFailed"),
        uploadFailed: t("upload.UploadProcess.uploadFailed"),
      };

      try {
        const runResult = await runUploadProcess(files, {
          repositoryId,
          control,
          markUnfinishedStopped,
          config: resolveUploadTransportConfig(uploadConfigQuery.data),
          messages,
          localizeProblem: (problem, fallback) => localizeAPIProblem(problem, t, fallback),
          generateHashCodes,
          initializeFileProgress,
          updateFileProgress,
          setUploadProgress,
          batchUpload,
          chunkedUpload,
        });

        if (runResult.results.some((result) => result.success && !isDuplicateResult(result))) {
          await invalidateAssetQueries();
        }

        const summary = summarizeUploadResults(
          runResult.results,
          runResult.resultSessions,
          fileArray[0],
          messages.uploadFailed,
        );
        if (!control?.signal.aborted) showUploadSummary(summary, t, showMessage);
        return summary;
      } catch (error: unknown) {
        const message = localizeAPIProblem(error, t, messages.processFailed);
        showMessage("error", message);
        return {
          uploaded: [],
          duplicates: [],
          failed: fileArray.map((file) => ({
            name: file.name,
            error: messages.processFailed,
            file,
          })),
        };
      } finally {
        setIsUploading(false);
        setUploadProgress(0);
      }
    },
    [
      batchUpload,
      chunkedUpload,
      generateHashCodes,
      initializeFileProgress,
      invalidateAssetQueries,
      markUnfinishedStopped,
      scopedRepositoryId,
      setUploadProgress,
      showMessage,
      t,
      updateFileProgress,
      uploadConfigQuery.data,
    ],
  );

  return {
    processFiles,
    isUploading,
    isGeneratingHashCodes,
    resetStatus: resetProgress,
    uploadProgress,
    hashcodeProgress,
    fileProgress,
    cancelHashing: cancelGeneration,
  };
}

function showUploadSummary(
  summary: ProcessResults,
  t: ReturnType<typeof useI18n>["t"],
  showMessage: ReturnType<typeof useMessage>,
): void {
  const { uploaded, duplicates, failed } = summary;
  if (failed.length > 0) {
    showMessage(
      "error",
      t("upload.UploadProcess.summaryPartial", {
        succeeded: uploaded.length,
        failed: failed.length,
      }),
    );
  } else if (duplicates.length > 0) {
    showMessage(
      uploaded.length > 0 ? "success" : "info",
      t(
        "upload.UploadProcess.summaryDuplicates",
        "Uploaded {{count}} files, skipped {{duplicates}} already in the Repository.",
        {
          count: uploaded.length,
          duplicates: duplicates.length,
        },
      ),
    );
  } else if (uploaded.length > 0) {
    showMessage("success", t("upload.UploadProcess.summarySuccess", { count: uploaded.length }));
  }
}
