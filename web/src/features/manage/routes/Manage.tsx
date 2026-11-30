import { useEffect } from "react";
import { Navigate } from "react-router-dom";
import { useOpenUploadDialog } from "@/features/upload";

/**
 * Upload is no longer a page. A visit to the old route opens the upload dialog
 * and returns to the Assets wall.
 */
export default function Manage() {
  const openUploadDialog = useOpenUploadDialog();
  useEffect(() => {
    openUploadDialog();
  }, [openUploadDialog]);
  return <Navigate to="/" replace />;
}
