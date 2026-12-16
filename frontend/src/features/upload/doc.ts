/**
 * # Upload
 *
 * Upload owns getting files into a Repository: the dialog, drops anywhere in
 * the signed-in app, the transfer (whole or chunked) and its tray.
 *
 * ## State
 *
 * {@link job} is the current upload, started by {@link startUpload} and shown by
 * {@link UploadTray}; {@link libraryVersion} tells walls that the library
 * changed.
 *
 * ## Flows
 *
 * ```mermaid
 * flowchart LR
 *   UploadDialog --> startUpload
 *   listenForDrops --> startUpload
 *   startUpload --> runUpload
 *   runUpload --> UploadTray
 * ```
 *
 * ## Data
 *
 * {@link runUpload} posts each file (chunked above {@link CHUNK_THRESHOLD}) and
 * follows its receipt until it is listed.
 *
 * @module
 */
import type { UploadDialog } from "./UploadDialog";
import type { UploadTray } from "./UploadTray";
import type { CHUNK_THRESHOLD, libraryVersion, runUpload } from "./process";
import type { job, listenForDrops, startUpload } from "./state";

export {};
