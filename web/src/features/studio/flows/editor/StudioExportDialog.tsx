import React from "react";
import { PhotoExportDialog } from "@/components/PhotoExportDialog/PhotoExportDialog";
import { useI18n } from "@/lib/i18n";
import type { PhotoExportArtifact, PhotoExportSettings } from "@/lib/photo-export/model";

type StudioExportDialogProps = {
  open: boolean;
  settings: PhotoExportSettings;
  onChange: (settings: PhotoExportSettings) => void;
  /** Pixel size of the final cropped, rotated and framed image; the dialog derives each size choice from it. */
  sourceWidth: number;
  sourceHeight: number;
  onExport: (settings: PhotoExportSettings, signal: AbortSignal) => Promise<PhotoExportArtifact>;
  onNotice: (message: string) => void;
  onClose: () => void;
};

/**
 * Studio's Export dialog: the shared photo-export dialog with Studio's formats
 * and wording. It shows the output pixel dimensions and file name live as the
 * format and size change. No byte estimate is shown because encoding happens
 * only on export, so the size of the file is not known before it.
 *
 * While an export runs the dialog cannot be dismissed and its controls are
 * locked; a failure is shown inside it and the settings are kept.
 */
export function StudioExportDialog({
  open,
  settings,
  onChange,
  sourceWidth,
  sourceHeight,
  onExport,
  onNotice,
  onClose,
}: StudioExportDialogProps): React.JSX.Element {
  const { t } = useI18n();
  return (
    <PhotoExportDialog
      open={open}
      settings={settings}
      onChange={onChange}
      sourceWidth={sourceWidth}
      sourceHeight={sourceHeight}
      formats={["jpeg", "png", "webp"]}
      sourceLabel={t(
        "photoExport.studioSource",
        "Exports your current edits at the available working resolution.",
      )}
      metadataNote={
        settings.format === "png"
          ? t("photoExport.pngMetadata", "Studio PNG exports do not include source metadata.")
          : t(
              "photoExport.studioMetadata",
              "Compatible camera, date and GPS metadata is preserved when available. Orientation and dimensions follow the edited image.",
            )
      }
      onExport={onExport}
      onNotice={onNotice}
      onClose={onClose}
    />
  );
}
