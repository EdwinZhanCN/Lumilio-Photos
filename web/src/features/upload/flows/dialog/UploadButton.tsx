import { Upload } from "lucide-react";
import { Button, IconButton } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n";
import { useUploadContext } from "../../state/useUploadContext.ts";

/** The top-bar Upload control. It opens the upload dialog. */
export default function UploadButton({ narrow = false }: { narrow?: boolean }) {
  const { t } = useI18n();
  const { openDialog } = useUploadContext();
  const label = t("shell.upload", "Upload");
  return narrow ? (
    <IconButton label={label} icon={<Upload />} onClick={openDialog} />
  ) : (
    <Button variant="outline" leadingIcon={<Upload />} onClick={openDialog}>
      {label}
    </Button>
  );
}
