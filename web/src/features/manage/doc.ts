/**
 * # Manage
 *
 * Manage keeps the retired `/upload` route working. Upload is no longer a
 * page: {@link Manage} opens the upload dialog through
 * {@link useOpenUploadDialog} and sends the visitor back to the Assets wall.
 * Storage administration lives on the Storage route inside
 * `features/repositories`.
 *
 * ## State
 *
 * {@link Manage} holds no state of its own.
 *
 * @module
 */
import type { useOpenUploadDialog } from "../upload/index.ts";
import type Manage from "./routes/Manage.tsx";

export {};
