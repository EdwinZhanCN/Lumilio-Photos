// The queue of folder requests to this computer's Server, one at a time. A
// request this window made opens the folder dialog at once: choosing there is
// its approval. Any other one is shown first and waits for an answer.
import { signal } from "nsh";
import { t } from "nsh/i18n";
import { approveFolderTask, chooseFolder, declineFolderTask, takeOwnRequest, watchFolderTasks, type FolderTask } from "../../platform/desktop";

/** The request someone at this computer has to answer; `null` when there is none. */
export const asked = signal<FolderTask | null>(null);
/** Why the last folder dialog could not be used; `null` once that is read. */
export const unusable = signal<string | null>(null);

let waiting: FolderTask[] = [];
/** Whether a folder dialog, or what follows it, is under way. */
let choosing = false;
/** Answered here; a list the Server sent before it heard may still have them. */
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
  if (current) asked.set(null);
  const task = waiting.find(({ id }) => !answered.has(id));
  if (!task) return;
  if (takeOwnRequest(task.requestId)) return void pick(task, show);
  asked.set(task);
  show();
}

/** Asks for the folder and gives it to the Server; choosing none declines. */
async function pick(task: FolderTask, show: () => void) {
  choosing = true;
  const [title, button] = dialogWords(task.kind);
  const folder = await chooseFolder(title, button).catch((error: unknown) => {
    unusable.set(error instanceof Error ? error.message : String(error));
    show();
    return null;
  });
  await answer(task, () => (folder === null ? declineFolderTask(task) : approveFolderTask(task, folder)));
  choosing = false;
  next(show);
}

/** Gives an answer. Whoever asked reads on the Storage page what became of the request. */
async function answer(task: FolderTask, give: () => Promise<void>) {
  answered.add(task.id);
  try {
    await give();
  } catch (error) {
    // If the Server did not hear it, its next list still has the request, and
    // it is asked about again.
    console.info(String(error));
    answered.delete(task.id);
    waiting = waiting.filter(({ id }) => id !== task.id);
  }
}

/** Agrees to `task`, if it is still the one shown: the folder dialog follows. */
export function agree(task: FolderTask, show: () => void) {
  if (asked()?.id !== task.id) return;
  asked.set(null);
  void pick(task, show);
}

/** Declines `task`, if it is still the one shown. */
export function decline(task: FolderTask, show: () => void) {
  if (asked()?.id !== task.id) return;
  asked.set(null);
  void answer(task, () => declineFolderTask(task));
  next(show);
}

/** The folder dialog's title and its button; macOS shows only the button. */
function dialogWords(kind: string): [title: string, button: string] {
  switch (kind) {
    case "authorize_storage_location":
      return [t("folderRequests.title.addLocation"), t("manage.repositories.hostAction.addLocation")];
    case "locate_storage_location":
      return [t("folderRequests.title.locateLocation"), t("storagePanel.action.reconnect")];
    case "locate_repository":
      return [t("folderRequests.title.locateRepository"), t("storagePanel.action.reconnect")];
    default:
      return [t("folderRequests.title.openRepository"), t("common.open")];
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
