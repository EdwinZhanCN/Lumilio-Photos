import { useEffect, useMemo, useRef, useState, type DragEvent } from "react";
import { Alert, Button, cx, Dialog, Field, Select } from "@lumilio/ui";
import { useMessage } from "@/features/notifications";
import { useWorkingRepository } from "@/features/repositories";
import { useI18n } from "@/lib/i18n";
import { formatBytes } from "@/lib/utils/formatters";
import { getAcceptString } from "../../model/accept-file-extensions.ts";
import { blockedReasonFor } from "../../model/blocked.ts";
import { partitionFiles } from "../../model/intake.ts";
import { blockedSentence } from "../../modules/intake/blockedCopy.ts";
import { dragHasFiles, filesFromDataTransfer } from "../../modules/intake/droppedFiles.ts";
import { useOnline } from "../../modules/intake/useOnline.ts";
import { useUploadContext } from "../../state/useUploadContext.ts";
import SupportedFormats from "./SupportedFormats.tsx";

/**
 * Where the person chooses the Repository and the files on purpose. Dropping
 * files anywhere else starts at once; this dialog is the deliberate path. It is
 * mounted once by `UploadProvider` and opened with `openDialog`.
 */
export default function UploadDialog() {
  const { t } = useI18n();
  const showMessage = useMessage();
  const online = useOnline();
  const { dialogOpen, closeDialog, startUpload } = useUploadContext();
  const {
    repositories,
    repositoriesQuery,
    workingRepositoryId,
    selectedRepository,
    setWorkingRepositoryId,
    getRepositoryLabel,
  } = useWorkingRepository();

  const [files, setFiles] = useState<File[]>([]);
  const [leftOut, setLeftOut] = useState(0);
  const [over, setOver] = useState(false);
  const filesInput = useRef<HTMLInputElement>(null);
  const folderInput = useRef<HTMLInputElement>(null);

  // A closed dialog keeps nothing staged.
  useEffect(() => {
    if (dialogOpen) return;
    setFiles([]);
    setLeftOut(0);
    setOver(false);
  }, [dialogOpen]);

  const target =
    selectedRepository ?? repositories.find((repository) => repository.role === "primary");
  const repositoryFailed = repositoriesQuery.isError;
  const blockedReason = repositoryFailed ? "unavailable" : blockedReasonFor({ online, target });
  const totalBytes = useMemo(() => files.reduce((sum, file) => sum + file.size, 0), [files]);

  const stage = (incoming: File[]) => {
    if (incoming.length === 0) return;
    const { accepted, rejected } = partitionFiles(incoming);
    setLeftOut((count) => count + rejected.length);
    if (accepted.length === 0) {
      showMessage(
        "error",
        t("upload.dialog.noneSupported", "None of those files can be uploaded."),
      );
      return;
    }
    setFiles((current) => [...current, ...accepted]);
  };

  const onDrop = (event: DragEvent) => {
    event.preventDefault();
    setOver(false);
    void filesFromDataTransfer(event.dataTransfer).then(stage);
  };

  const submit = () => {
    startUpload(files, { repositoryId: target?.id });
    closeDialog();
  };

  const options = repositories.map((repository) => ({
    value: repository.id,
    label: getRepositoryLabel(repository),
  }));

  return (
    <Dialog
      open={dialogOpen}
      onOpenChange={(next) => {
        if (!next) closeDialog();
      }}
      title={t("upload.dialog.title", "Upload")}
      description={t(
        "upload.dialog.description",
        "Choose the Repository and the files to send. Dropping files anywhere in the app uploads them at once to the Repository used last.",
      )}
      primaryAction={{
        label: t("upload.dialog.action", "Upload"),
        onClick: submit,
        disabled: files.length === 0 || blockedReason !== undefined,
      }}
    >
      <div className="flex flex-col gap-4">
        <Field label={t("upload.dialog.repository", "Repository")}>
          <Select
            value={target?.id ?? workingRepositoryId}
            onValueChange={(value) => setWorkingRepositoryId(value || null)}
            options={options}
            disabled={repositoriesQuery.isLoading || repositoryFailed}
          />
        </Field>

        {blockedReason ? (
          <Alert tone="warning">
            {repositoryFailed
              ? t("navbar.repository.unavailable", "Repository options unavailable")
              : blockedSentence[blockedReason](t)}
          </Alert>
        ) : null}

        <div
          data-upload-dropzone
          onDragOver={(event) => {
            if (!dragHasFiles(event.dataTransfer)) return;
            event.preventDefault();
            setOver(true);
          }}
          onDragLeave={() => setOver(false)}
          onDrop={onDrop}
          className={cx(
            "flex flex-col gap-3 rounded-lg border bg-bg-sunken p-4",
            over ? "border-accent" : "border-border-strong",
          )}
        >
          <p className="text-body text-fg">
            {files.length > 0
              ? t(
                  "upload.dialog.staged",
                  "{{count, number}} files, {{size}}, are ready to upload.",
                  {
                    count: files.length,
                    size: formatBytes(totalBytes, 1),
                  },
                )
              : t("upload.dialog.drop", "Drop files or folders here, or choose them.")}
          </p>
          {leftOut > 0 ? (
            <p className="text-caption text-fg-muted">
              {t(
                "upload.dialog.leftOut",
                "{{count, number}} files were left out because their format is not supported.",
                { count: leftOut },
              )}
            </p>
          ) : null}
          <div className="flex flex-wrap gap-2">
            <Button size="sm" onClick={() => filesInput.current?.click()}>
              {t("upload.dialog.chooseFiles", "Choose files")}
            </Button>
            <Button size="sm" onClick={() => folderInput.current?.click()}>
              {t("upload.dialog.chooseFolder", "Choose a folder")}
            </Button>
            {files.length > 0 ? (
              <Button
                size="sm"
                variant="ghost"
                onClick={() => {
                  setFiles([]);
                  setLeftOut(0);
                }}
              >
                {t("upload.dialog.clear", "Clear")}
              </Button>
            ) : null}
          </div>
        </div>

        <input
          ref={filesInput}
          type="file"
          multiple
          hidden
          accept={getAcceptString()}
          onChange={(event) => {
            stage(Array.from(event.target.files ?? []));
            event.target.value = "";
          }}
        />
        <input
          ref={(element) => {
            folderInput.current = element;
            if (element) element.webkitdirectory = true;
          }}
          type="file"
          hidden
          onChange={(event) => {
            stage(Array.from(event.target.files ?? []));
            event.target.value = "";
          }}
        />

        <SupportedFormats />
      </div>
    </Dialog>
  );
}
