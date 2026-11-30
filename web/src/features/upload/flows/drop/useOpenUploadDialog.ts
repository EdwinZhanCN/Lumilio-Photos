import { useUploadContext } from "../../state/useUploadContext.ts";

/** Opens the upload dialog from anywhere under `UploadProvider`. */
export function useOpenUploadDialog(): () => void {
  return useUploadContext().openDialog;
}
