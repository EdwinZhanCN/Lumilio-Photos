/**
 * Upload feature public entry.
 *
 * Upload is not a page. The shell mounts, in this order:
 *
 * - `UploadProvider` around the app (it also hosts the one upload dialog),
 * - `UploadDropTarget` around the app content,
 * - `UploadTray` once, fixed at the bottom right,
 * - `UploadButton` in the top bar.
 */

export { UploadProvider } from "./state/UploadProvider";
export { useUploadContext } from "./state/useUploadContext";
export { default as UploadButton } from "./flows/dialog/UploadButton";
export { default as UploadDialog } from "./flows/dialog/UploadDialog";
export { default as UploadDropTarget } from "./flows/drop/UploadDropTarget";
export { default as UploadTray } from "./flows/tray/UploadTray";
export { useOpenUploadDialog } from "./flows/drop/useOpenUploadDialog";
/** @deprecated Renamed; the shell should render `UploadButton` and `UploadTray`. */
export { default as NavbarUploadQueue } from "./flows/dialog/UploadButton";
