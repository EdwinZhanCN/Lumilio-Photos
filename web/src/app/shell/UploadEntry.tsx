import type { ReactNode } from "react";
import { useNavigate } from "react-router-dom";
import { Upload } from "lucide-react";
import { Button, IconButton } from "@lumilio/ui";
import { NavbarUploadQueue, useUploadContext } from "@/features/upload";
import { useI18n } from "@/lib/i18n.tsx";

/**
 * The top-bar Upload button. It opens the upload page for now. While files are
 * being sent the upload feature's own queue indicator takes its place, so
 * progress stays visible until the upload tray replaces both.
 */
export default function UploadEntry({ narrow }: { narrow: boolean }): ReactNode {
  const { t } = useI18n();
  const navigate = useNavigate();
  const { state, fileProgress, isProcessing } = useUploadContext();
  const busy = fileProgress.length > 0 || state.files.length > 0 || isProcessing;
  if (busy) return <NavbarUploadQueue />;

  const label = t("shell.upload", "Upload");
  const open = () => void navigate("/upload");
  return narrow ? (
    <IconButton label={label} icon={<Upload />} onClick={open} />
  ) : (
    <Button variant="outline" leadingIcon={<Upload />} onClick={open}>
      {label}
    </Button>
  );
}
