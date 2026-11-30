import { useContext } from "react";
import { UploadContext, type UploadContextValue } from "./context.ts";

/**
 * Access to the upload jobs and their controls. Must be used under an
 * `UploadProvider`.
 *
 * @throws Error if used outside of UploadProvider
 */
export const useUploadContext = (): UploadContextValue => {
  const context = useContext(UploadContext);
  if (context === undefined) {
    throw new Error("useUploadContext must be used within an UploadProvider");
  }
  return context;
};
