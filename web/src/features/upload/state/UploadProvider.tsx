import {
  useCallback,
  useEffect,
  useMemo,
  useReducer,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { useWorkingRepository } from "@/features/repositories";
import { createUUID } from "@/lib/uuid";
import UploadDialog from "../flows/dialog/UploadDialog";
import { blockedReasonFor } from "../model/blocked.ts";
import { summarizeProgress } from "../model/job-summary.ts";
import { SAMPLE_INTERVAL_MS } from "../model/transfer-meter.ts";
import { createUploadControl } from "../modules/process/control.ts";
import { useUploadProcess } from "../modules/process/useUploadProcess";
import type { FailedFile, UploadControl } from "../modules/process/types.ts";
import { UploadContext, type StartUploadOptions } from "./context.ts";
import { createJob, isActivePhase, jobsReducer } from "./jobs.ts";

const NO_FILES: File[] = [];
const LEGACY_STATE = { files: NO_FILES, previews: [] as string[], isDragging: false };

interface Settled {
  id: string;
  failed: FailedFile[];
  stopped: boolean;
}

/**
 * Owns every upload job of the session. Jobs run one after another through the
 * existing upload pipeline; the tray reads them, the dialog and the drop target
 * add to them. Nothing here is persisted: an interrupted job is not resumable
 * after a reload, though a chunked transfer resumes when its file is sent again.
 */
export function UploadProvider({ children }: { children: ReactNode }) {
  const [jobs, dispatch] = useReducer(jobsReducer, []);
  const [dialogOpen, setDialogOpen] = useState(false);
  const [settled, setSettled] = useState<Settled | null>(null);
  const upload = useUploadProcess();
  const { repositories, scopedRepositoryId, selectedRepository, getRepositoryLabel } =
    useWorkingRepository();

  const controls = useRef(new Map<string, UploadControl>());
  const started = useRef(new Set<string>());
  const lastSampleAt = useRef(0);
  const latest = useRef({ jobs, upload });
  useEffect(() => {
    latest.current = { jobs, upload };
  });

  const activeJob = jobs.find((job) => isActivePhase(job.phase));
  const nextJobId = activeJob ? undefined : jobs.find((job) => job.phase === "queued")?.id;

  // Run the next queued job when the slot is free.
  useEffect(() => {
    if (!nextJobId || started.current.has(nextJobId)) return;
    const job = latest.current.jobs.find((candidate) => candidate.id === nextJobId);
    if (!job) return;
    started.current.add(job.id);

    const control = createUploadControl();
    controls.current.set(job.id, control);
    latest.current.upload.resetStatus();
    dispatch({ type: "start", id: job.id, now: Date.now() });

    void latest.current.upload
      .processFiles(job.files, { repositoryId: job.repositoryId, control })
      .then((result) => result.failed)
      .catch((): FailedFile[] => [])
      .then((failed) => {
        controls.current.delete(job.id);
        setSettled({ id: job.id, failed, stopped: control.signal.aborted });
      });
  }, [nextJobId]);

  // Close a job from the freshest per-file progress, after the last updates rendered.
  useEffect(() => {
    if (!settled) return;
    const job = latest.current.jobs.find((candidate) => candidate.id === settled.id);
    if (job) {
      dispatch({
        type: "finish",
        id: settled.id,
        now: Date.now(),
        failed: settled.failed,
        stopped: settled.stopped,
        summary: summarizeProgress(upload.fileProgress, job.summary),
      });
    }
    setSettled(null);
  }, [settled, upload.fileProgress]);

  // Sample the active job at most four times a second, with a trailing sample.
  const activeId = activeJob?.id;
  useEffect(() => {
    if (!activeId) return;
    const sample = () => {
      const job = latest.current.jobs.find((candidate) => candidate.id === activeId);
      if (!job) return;
      lastSampleAt.current = Date.now();
      dispatch({
        type: "progress",
        id: activeId,
        now: lastSampleAt.current,
        summary: summarizeProgress(upload.fileProgress, job.summary),
      });
    };
    const wait = SAMPLE_INTERVAL_MS - (Date.now() - lastSampleAt.current);
    if (wait <= 0) {
      sample();
      return;
    }
    const timer = window.setTimeout(sample, wait);
    return () => window.clearTimeout(timer);
  }, [activeId, upload.fileProgress]);

  const startUpload = useCallback(
    (files: File[], options: StartUploadOptions = {}) => {
      if (files.length === 0) return;
      const targetId = options.repositoryId ?? scopedRepositoryId;
      const target =
        repositories.find((repository) => repository.id === targetId) ??
        selectedRepository ??
        repositories.find((repository) => repository.role === "primary");

      const blockedReason = blockedReasonFor({ online: navigator.onLine, target });

      dispatch({
        type: "enqueue",
        job: createJob({
          id: createUUID(),
          files,
          repositoryId: target?.id,
          repositoryName: target ? getRepositoryLabel(target) : undefined,
          blockedReason,
        }),
      });
    },
    [getRepositoryLabel, repositories, scopedRepositoryId, selectedRepository],
  );

  const pauseJob = useCallback((id: string) => {
    controls.current.get(id)?.pause();
    dispatch({ type: "pause", id, now: Date.now() });
  }, []);

  const resumeJob = useCallback((id: string) => {
    controls.current.get(id)?.resume();
    dispatch({ type: "resume", id, now: Date.now() });
  }, []);

  const stopJob = useCallback((id: string) => {
    const job = latest.current.jobs.find((candidate) => candidate.id === id);
    if (!job) return;
    if (job.phase === "queued") {
      dispatch({ type: "dismiss", id });
      return;
    }
    controls.current.get(id)?.stop();
    latest.current.upload.cancelHashing();
    dispatch({ type: "stopping", id, now: Date.now() });
  }, []);

  const dismissJob = useCallback((id: string) => {
    dispatch({ type: "dismiss", id });
  }, []);

  const retryJob = useCallback(
    (id: string) => {
      const job = latest.current.jobs.find((candidate) => candidate.id === id);
      if (!job) return;
      const files = job.phase === "blocked" ? job.files : job.failed.map((failure) => failure.file);
      if (files.length === 0) return;
      dispatch({ type: "dismiss", id });
      startUpload(files, { repositoryId: job.repositoryId });
    },
    [startUpload],
  );

  const openDialog = useCallback(() => setDialogOpen(true), []);
  const closeDialog = useCallback(() => setDialogOpen(false), []);

  const value = useMemo(
    () => ({
      jobs,
      startUpload,
      pauseJob,
      resumeJob,
      stopJob,
      retryJob,
      dismissJob,
      dialogOpen,
      openDialog,
      closeDialog,
      state: LEGACY_STATE,
      fileProgress: upload.fileProgress,
      isProcessing: activeJob !== undefined,
    }),
    [
      jobs,
      startUpload,
      pauseJob,
      resumeJob,
      stopJob,
      retryJob,
      dismissJob,
      dialogOpen,
      openDialog,
      closeDialog,
      upload.fileProgress,
      activeJob,
    ],
  );

  return (
    <UploadContext.Provider value={value}>
      {children}
      <UploadDialog />
    </UploadContext.Provider>
  );
}
