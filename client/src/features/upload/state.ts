// The upload jobs and dialog (web/'s UploadProvider and UploadContext). Every
// job of the session is in `jobs`, run one after another; the tray reads them,
// the dialog and drops add to them, and a drop that cannot start (the Server
// unreachable, a Repository that will not take uploads) is kept as blocked.
// The per-file progress of the job being sent stays out of the signal and is
// summarized into it at most four times a second, which also samples its speed
// meter (web/'s sampling). Pause, Resume and Stop act on the job's control
// (model/control); Retry sends a finished job's failed files, or a blocked
// job's, again as a new job. The host keeps a job's files until nothing can
// send them again: the sent ones when the job ends, the failed ones when it is
// dismissed or retried. Nothing is persisted: a reload forgets the jobs.
import { signal } from "nsh";
import { t } from "nsh/i18n";
import { reachability } from "../../lib/health";
import { toast } from "../../lib/toast";
import { noteTransfers } from "../../lib/transfers";
import type { PickedFile } from "../../platform/files";
import { fileDropTarget, onFilesDropped, releaseFiles } from "../../platform/files";
import { readPreference, writePreference } from "../../platform/storage";
import { loadRepositoryOptions, repositoryDisplayName, type RepositoryOption } from "../repositories";
import { blockedReasonFor, type BlockedReason } from "./model/blocked";
import { createUploadControl, type UploadControl } from "./model/control";
import { emptySummary, summarizeProgress } from "./model/job-summary";
import { createJob, isActivePhase, jobsReducer, nextQueued, overallProgress, type FailedFile, type JobsAction, type UploadJob } from "./model/jobs";
import { SAMPLE_INTERVAL_MS } from "./model/transfer-meter";
import { partitionFiles } from "./model/intake";
import { runUpload } from "./process";
import type { FileUploadProgress } from "./types";

export const dialogOpen = signal(false);

/** While the dialog is open, a drop is staged there instead (web/'s UploadDropTarget steps aside). */
let dialogStage: ((files: PickedFile[]) => void) | null = null;
export function stageDropsInDialog(stage: (files: PickedFile[]) => void): () => void {
  dialogStage = stage;
  return () => {
    if (dialogStage === stage) dialogStage = null;
  };
}

/**
 * Opens the Upload dialog with `files`. They come from outside the app (its
 * icon, Open With), where nothing says which Repository they go to.
 */
export async function offerUpload(files: Promise<PickedFile[]>): Promise<void> {
  const found = await readable(files);
  if (found.length === 0) return;
  dialogStage?.(found);
  dialogOpen.set(true);
}

/** Every upload job of the session, in the order they were started; the tray shows each. */
export const jobs = signal<UploadJob<PickedFile>[]>([]);
noteTransfers(() => overallProgress(jobs()) !== null);

/** The Repository used last (web/'s working Repository): drops go there. */
export const lastRepositoryId = signal<string | null>(null);
void readPreference<string | null>("uploadRepositoryId", null).then((id) => lastRepositoryId.set(id));

/** The job being sent: its control and its per-file progress, sampled into `jobs`. */
interface Run {
  id: string;
  files: PickedFile[];
  control: UploadControl;
  progress: FileUploadProgress[];
  lastSampleAt: number;
  timer?: ReturnType<typeof setTimeout>;
}
let active: Run | null = null;
let nextId = 0;
const retrying = new Set<string>();

const finishedListeners = new Set<(job: UploadJob<PickedFile>) => void>();
/** Hears each job that ends, stopped ones included; returns the unsubscribe. */
export function onJobFinished(listener: (job: UploadJob<PickedFile>) => void): () => void {
  finishedListeners.add(listener);
  return () => finishedListeners.delete(listener);
}

const dispatch = (action: JobsAction<PickedFile>) => jobs.set(jobsReducer(jobs(), action));
const find = (id: string) => jobs().find((job) => job.id === id);

export interface StartUploadOptions {
  /** Destination Repository; without one the Server takes the Primary. */
  repositoryId?: string;
  /** Its display name, for "Uploading … to …". */
  repositoryName?: string;
  /** Why it cannot start: the job is kept as blocked, with Retry. */
  blockedReason?: BlockedReason;
}

/** Adds a job (in place of `replaces`, a retried one) and starts it when the slot is free. */
function enqueue(files: PickedFile[], options: StartUploadOptions, replaces?: string): void {
  if (options.repositoryId && options.repositoryId !== lastRepositoryId()) {
    lastRepositoryId.set(options.repositoryId);
    void writePreference("uploadRepositoryId", options.repositoryId);
  }
  const current = replaces ? jobsReducer(jobs(), { type: "dismiss", id: replaces }) : jobs();
  jobs.set(jobsReducer(current, { type: "enqueue", job: createJob({ id: `upload-${++nextId}`, files, ...options }) }));
  pump();
}

/** Starts at once (no confirmation), after any job before it. */
export function startUpload(files: PickedFile[], options: StartUploadOptions = {}): void {
  if (files.length === 0) return;
  enqueue(files, options);
}

/**
 * Why an upload to this Repository cannot start now (web/'s startUpload
 * check), with the Repository it goes to and its name. When the Repository
 * list cannot be read, nothing is blocked: the Server decides.
 */
async function admit(repositoryId: string | undefined): Promise<StartUploadOptions> {
  if (reachability() === "unreachable") return { repositoryId, blockedReason: "offline" };
  let options: RepositoryOption[] = [];
  try {
    options = await loadRepositoryOptions();
  } catch {
    // The Server answers for the upload itself.
  }
  const target = options.find((option) => option.id === repositoryId) ?? options.find((option) => option.role === "primary");
  if (!target) return { repositoryId };
  return { repositoryId: target.id, repositoryName: repositoryDisplayName(target), blockedReason: blockedReasonFor({ online: true, target }) };
}

function sample(run: Run): void {
  run.timer = undefined;
  const job = active === run ? find(run.id) : undefined;
  if (!job) return;
  run.lastSampleAt = Date.now();
  dispatch({ type: "progress", id: run.id, now: run.lastSampleAt, summary: summarizeProgress(run.progress, job.summary) });
}

/** Samples now when one is due, else once the interval has passed (the trailing sample reads the newest progress). */
function scheduleSample(run: Run): void {
  if (run.timer !== undefined) return;
  const wait = SAMPLE_INTERVAL_MS - (Date.now() - run.lastSampleAt);
  if (wait <= 0) sample(run);
  else run.timer = setTimeout(() => sample(run), wait);
}

/** Runs the next queued job when no job is being sent. */
function pump(): void {
  if (active) return;
  const job = nextQueued(jobs());
  if (!job) return;
  const run: Run = {
    id: job.id,
    files: job.files,
    control: createUploadControl(),
    progress: job.files.map((file, index) => ({ fileName: file.name, size: file.size, progress: 0, status: "pending", sessionId: String(index), isChunked: false })),
    lastSampleAt: Date.now(),
  };
  active = run;
  dispatch({ type: "start", id: job.id, now: run.lastSampleAt });
  void runUpload(job.files, {
    repositoryId: job.repositoryId,
    control: run.control,
    onProgress: (index, update) => {
      run.progress[index] = { ...run.progress[index]!, ...update };
      scheduleSample(run);
    },
  })
    .catch((error: unknown) => {
      // The job could not run (its configuration, say): what it had not sent failed, unless it was stopped.
      if (run.control.signal.aborted) return;
      const message = String((error as Error | undefined)?.message ?? error);
      run.progress = run.progress.map((item) => (item.status === "pending" || item.status === "uploading" ? { ...item, status: "failed" as const, error: message } : item));
    })
    .then(() => finish(run));
}

function finish(run: Run): void {
  if (run.timer !== undefined) clearTimeout(run.timer);
  // Files never answered for were not sent (Stop).
  const progress = run.progress.map((item) => (item.status === "pending" || item.status === "uploading" ? { ...item, status: "stopped" as const } : item));
  const failed: FailedFile<PickedFile>[] = progress.flatMap((item, index) => (item.status === "failed" ? [{ name: item.fileName, error: item.error ?? "", file: run.files[index]! }] : []));
  dispatch({
    type: "finish",
    id: run.id,
    now: Date.now(),
    failed,
    stopped: run.control.signal.aborted,
    summary: summarizeProgress(progress, emptySummary(run.files)),
  });
  // Failed files stay with the host for Retry; the rest are let go.
  const kept = new Set(failed.map((failure) => failure.file));
  void releaseFiles(run.files.filter((file) => !kept.has(file)));
  active = null;
  pump();
  const job = find(run.id);
  if (job) finishedListeners.forEach((listener) => listener(job));
}

/** Holds the requests not yet sent; the ones in flight finish. */
export function pauseJob(id: string): void {
  if (active?.id === id) active.control.pause();
  dispatch({ type: "pause", id, now: Date.now() });
}

/** Lets the held requests go on, from where the job stopped. */
export function resumeJob(id: string): void {
  if (active?.id === id) active.control.resume();
  dispatch({ type: "resume", id, now: Date.now() });
}

/** Stops a job being sent (it ends as stopped), or cancels a queued one. */
export function stopJob(id: string): void {
  const job = find(id);
  if (!job) return;
  if (job.phase === "queued") {
    dispatch({ type: "dismiss", id });
    void releaseFiles(job.files);
    return;
  }
  if (active?.id === id) active.control.stop();
  dispatch({ type: "stopping", id, now: Date.now() });
}

/** Removes a finished or blocked job from the tray, letting go of the files it kept. */
export function dismissJob(id: string): void {
  const job = find(id);
  if (!job || isActivePhase(job.phase)) return;
  dispatch({ type: "dismiss", id });
  void releaseFiles(job.phase === "finished" ? job.failed.map((failure) => failure.file) : job.files);
}

/** Sends the failed files of a finished job again, or a blocked job's files, as a new job in its place. */
export function retryJob(id: string): void {
  const job = find(id);
  if (!job || retrying.has(id)) return;
  const files = job.phase === "blocked" ? job.files : job.failed.map((failure) => failure.file);
  if (files.length === 0) return;
  retrying.add(id);
  void admit(job.repositoryId).then((admission) => {
    retrying.delete(id);
    if (!find(id)) return;
    enqueue(files, { ...admission, repositoryName: admission.repositoryName ?? job.repositoryName }, id);
  });
}

/**
 * Files dropped anywhere in the app upload to the Repository used last
 * (web/'s drop flow); unsupported formats are left out. While the Upload
 * dialog is open they are staged there instead. A drop while a job is being
 * sent waits in the queue. Returns the unsubscribe.
 */
export function listenForDrops(): () => void {
  return onFilesDropped(takeDrop);
}

function takeDrop(dropped: PickedFile[]): void {
  if (dialogOpen() && dialogStage) {
    dialogStage(dropped);
    return;
  }
  const { accepted, rejected } = partitionFiles(dropped);
  void releaseFiles(rejected);
  if (accepted.length === 0) {
    toast(t("upload.dialog.noneSupported"), { tone: "danger" });
    return;
  }
  void admit(lastRepositoryId() ?? undefined).then((admission) => startUpload(accepted, admission));
}

/** Files the user chose or dropped, or none and a message when they cannot be read. */
export async function readable(files: Promise<PickedFile[]>): Promise<PickedFile[]> {
  try {
    return await files;
  } catch (error) {
    // The reason names the file.
    toast(t("upload.dialog.unreadable"), { tone: "danger", description: String((error as Error | undefined)?.message ?? error) });
    return [];
  }
}

/**
 * Props of the views that take a desktop app's drops, as {@link listenForDrops}
 * takes the page's on the web: the Shell, and the Upload dialog over it.
 */
export const dropTarget = fileDropTarget(async (dropped) => {
  if (!dropped) {
    toast(t("upload.dialog.notLocal"), { tone: "danger" });
    return;
  }
  const files = await readable(dropped);
  if (files.length > 0) takeDrop(files);
});
