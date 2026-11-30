import { useEffect, useRef, useState, type ReactNode } from "react";
import { useMessage } from "@/features/notifications";
import { useWorkingRepository } from "@/features/repositories";
import { useI18n } from "@/lib/i18n";
import { partitionFiles } from "../../model/intake.ts";
import { dragHasFiles, filesFromDataTransfer } from "../../modules/intake/droppedFiles.ts";
import { useUploadContext } from "../../state/useUploadContext.ts";

/**
 * Mount once around the app. Dropping files anywhere starts the upload at once,
 * to the Repository used last, with no confirmation: Pause and Stop in the tray
 * take the place of one. While files are dragged over the window it draws a
 * quiet outline and one sentence, and nothing else.
 */
export default function UploadDropTarget({ children }: { children?: ReactNode }) {
  const { t } = useI18n();
  const showMessage = useMessage();
  const { startUpload, dialogOpen } = useUploadContext();
  const { selectedRepository, getRepositoryLabel } = useWorkingRepository();
  const [dragging, setDragging] = useState(false);

  // The listeners are attached once; they read the latest props through a ref.
  const latest = useRef({ startUpload, dialogOpen, showMessage, t });
  useEffect(() => {
    latest.current = { startUpload, dialogOpen, showMessage, t };
  });

  useEffect(() => {
    let depth = 0;

    const onDragEnter = (event: DragEvent) => {
      if (!dragHasFiles(event.dataTransfer)) return;
      depth += 1;
      if (!latest.current.dialogOpen) setDragging(true);
    };
    const onDragOver = (event: DragEvent) => {
      if (!dragHasFiles(event.dataTransfer)) return;
      // Without this the browser would open the file instead of dropping it.
      event.preventDefault();
    };
    const onDragLeave = (event: DragEvent) => {
      if (!dragHasFiles(event.dataTransfer)) return;
      depth = Math.max(0, depth - 1);
      if (depth === 0) setDragging(false);
    };
    const onDrop = (event: DragEvent) => {
      if (!dragHasFiles(event.dataTransfer)) return;
      event.preventDefault();
      depth = 0;
      setDragging(false);
      const current = latest.current;
      // The dialog has its own drop zone; a drop beside it starts nothing.
      if (current.dialogOpen) return;
      if (!navigator.onLine) {
        current.showMessage(
          "error",
          current.t("upload.drop.offline", "You are offline, so nothing was uploaded."),
        );
        return;
      }
      void filesFromDataTransfer(event.dataTransfer!).then((files) => {
        const { accepted, rejected } = partitionFiles(files);
        if (rejected.length > 0) {
          latest.current.showMessage(
            "info",
            latest.current.t(
              "upload.drop.leftOut",
              "{{count, number}} files were left out because their format is not supported.",
              { count: rejected.length },
            ),
          );
        }
        if (accepted.length > 0) latest.current.startUpload(accepted);
      });
    };

    window.addEventListener("dragenter", onDragEnter);
    window.addEventListener("dragover", onDragOver);
    window.addEventListener("dragleave", onDragLeave);
    window.addEventListener("drop", onDrop);
    return () => {
      window.removeEventListener("dragenter", onDragEnter);
      window.removeEventListener("dragover", onDragOver);
      window.removeEventListener("dragleave", onDragLeave);
      window.removeEventListener("drop", onDrop);
    };
  }, []);

  return (
    <>
      {children}
      {dragging ? (
        <div aria-hidden className="pointer-events-none fixed inset-0 z-overlay p-2">
          <div className="flex size-full items-center justify-center rounded-lg border border-accent">
            <p className="rounded-md bg-bg-raised px-3 py-2 text-body font-medium text-fg shadow-overlay">
              {selectedRepository
                ? t("upload.drop.toRepository", "Drop to upload to {{repository}}.", {
                    repository: getRepositoryLabel(selectedRepository),
                  })
                : t("upload.drop.here", "Drop to upload.")}
            </p>
          </div>
        </div>
      ) : null}
    </>
  );
}
