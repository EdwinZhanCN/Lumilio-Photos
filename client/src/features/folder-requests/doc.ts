/**
 * # Folder requests
 *
 * Folder requests is the desktop app's side of the Storage page's native
 * tasks: an administrator asks for a folder on the computer that runs the
 * Server, and the person there chooses it. It exists only while the app runs
 * this computer's own Server.
 *
 * ## State
 *
 * {@link asked} is the request on screen. The Server keeps the requests and
 * says what became of them; here is only the queue, one folder dialog at a
 * time. {@link unusable} is why a dialog could not be used.
 *
 * ## Flows
 *
 * ```mermaid
 * flowchart LR
 *   FolderRequests --> watchRequests
 *   watchRequests -->|made by this window| chooseFolder
 *   watchRequests -->|any other| asked
 *   asked -->|agree| chooseFolder
 *   asked -->|decline| declineFolderTask
 *   chooseFolder --> approveFolderTask
 * ```
 *
 * ## Data
 *
 * {@link watchFolderTasks} tells the requests that wait,
 * {@link approveFolderTask} and {@link declineFolderTask} answer one, all over
 * the Server's host interface, whose key never leaves the native crate. The
 * path goes nowhere else. {@link takeOwnRequest} knows the requests this window
 * made by the key it gave them; what a request says of itself decides nothing.
 *
 * @module
 */
import type { approveFolderTask, chooseFolder, declineFolderTask, takeOwnRequest, watchFolderTasks } from "../../platform/desktop";
import type { FolderRequests } from "./FolderRequests";
import type { asked, unusable, watchRequests } from "./requests";

export {};
