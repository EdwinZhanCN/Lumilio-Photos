// The queue of folder requests to this computer's Server, one at a time. A
// request this window made opens the folder dialog at once: choosing there is
// its approval. Any other one is shown first and waits for an answer.
import { signal } from "nsh";
import { t } from "nsh/i18n";
import { approveFolderTask, chooseFolder, declineFolderTask, takeOwnRequest, watchFolderTasks, type FolderTask } from "../../platform/desktop";

/** The request someone at this computer has to answer; `null` when there is none. */
export const asked = signal<FolderTask | null>(null);

let waiting: FolderTask[] = [];
/** Whether a folder dialog, or what follows it, is under way. */
let choosing = false;
/** Answered here; the Server's next list may still have them. */
const answered = new Set<string>();

/** Watches the requests until the Server ends. `show` brings the window to the front. */
export function watchRequests(show: () => void): Promise<void> {
  return watchFolderTasks((tasks) => {
    waiting = tasks;
    next(show);
  });
}

function next(show: () => void) {
  if (choosing) return;
  // One that was cancelled or has expired needs no answer any more.
  const current = asked();
  if (current && waiting.some(({ id }) => id === current.id)) return;
  asked.set(null);
  const task = waiting.find(({ id }) => !answered.has(id));
  if (!task) return;
  if (takeOwnRequest(task.requestId)) return void pick(task, show);
  asked.set(task);
  show();
}

/** Asks for the folder and gives it to the Server; choosing none declines. */
async function pick(task: FolderTask, show: () => void) {
  choosing = true;
  answered.add(task.id);
  const failed = (error: unknown) => console.warn(String(error));
  const folder = await chooseFolder(dialogTitle(task.kind), t("folderRequests.choose")).catch((error: unknown) => (failed(error), null));
  // Whoever asked reads on the Storage page what became of the request.
  await (folder === null ? declineFolderTask(task) : approveFolderTask(task, folder)).catch(failed);
  choosing = false;
  next(show);
}

/** Agrees to the request shown: the folder dialog follows. */
export function agree(show: () => void) {
  const task = asked();
  if (!task) return;
  asked.set(null);
  void pick(task, show);
}

/** Declines the request shown. */
export function decline(show: () => void) {
  const task = asked();
  if (!task) return;
  answered.add(task.id);
  asked.set(null);
  void declineFolderTask(task).catch((error: unknown) => console.warn(String(error)));
  next(show);
}

function dialogTitle(kind: string): string {
  switch (kind) {
    case "authorize_storage_location":
      return t("folderRequests.title.addLocation");
    case "locate_storage_location":
      return t("folderRequests.title.locateLocation");
    case "locate_repository":
      return t("folderRequests.title.locateRepository");
    default:
      return t("folderRequests.title.openRepository");
  }
}

/** What the request is for, and who makes it. */
export function requestSentence(task: FolderTask): string {
  const actor = task.actor || t("folderRequests.unknownActor");
  switch (task.kind) {
    case "authorize_storage_location":
      return task.name ? t("folderRequests.asks.addNamedLocation", { actor, name: task.name }) : t("folderRequests.asks.addLocation", { actor });
    case "locate_storage_location":
      return t("folderRequests.asks.locateLocation", { actor, name: task.target });
    case "locate_repository":
      return t("folderRequests.asks.locateRepository", { actor, name: task.target });
    default:
      return t("folderRequests.asks.openRepository", { actor });
  }
}
