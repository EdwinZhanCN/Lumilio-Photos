import type { ReactNode } from "react";
import { UploadButton } from "@/features/upload";

/** The top-bar Upload button: it opens the upload dialog. Progress lives in the tray. */
export default function UploadEntry({ narrow }: { narrow: boolean }): ReactNode {
  return <UploadButton narrow={narrow} />;
}
