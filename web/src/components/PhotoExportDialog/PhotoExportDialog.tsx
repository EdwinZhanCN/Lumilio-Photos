import { useEffect, useRef, useState } from "react";
import { Alert, Dialog, Field, Input, Select, Slider } from "@lumilio/ui";
import { DefinitionList } from "@/components/ledger";
import { useI18n } from "@/lib/i18n";
import { isAbortProblem, localizeAPIProblem } from "@/lib/http-commons/problem";
import { downloadPhotoBlob } from "@/lib/photo-export/download";
import {
  exportDimensions,
  photoExportFilename,
  PHOTO_EXPORT_MIME,
  type PhotoExportArtifact,
  type PhotoExportFormat,
  type PhotoExportSettings,
} from "@/lib/photo-export/model";

type Props = {
  open: boolean;
  settings: PhotoExportSettings;
  onChange: (settings: PhotoExportSettings) => void;
  formats: readonly PhotoExportFormat[];
  sourceWidth: number;
  sourceHeight: number;
  sourceLabel: string;
  metadataNote: string;
  onExport: (settings: PhotoExportSettings, signal: AbortSignal) => Promise<PhotoExportArtifact>;
  onClose: () => void;
  onNotice: (message: string) => void;
};

/** Presentation and download lifecycle only; callers own source acquisition/rendering. */
export function PhotoExportDialog({
  open,
  settings,
  onChange,
  formats,
  sourceWidth,
  sourceHeight,
  sourceLabel,
  metadataNote,
  onExport,
  onClose,
  onNotice,
}: Props) {
  const { t } = useI18n();
  const running = useRef<AbortController | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const dimensions = exportDimensions(sourceWidth, sourceHeight, settings.sizeMode);
  const longEdge = Math.max(sourceWidth, sourceHeight, 1);
  useEffect(() => {
    if (open) {
      setError(null);
    } else {
      running.current?.abort();
    }
  }, [open]);
  useEffect(
    () => () => {
      running.current?.abort();
    },
    [],
  );

  const submit = async () => {
    if (running.current || !formats.includes(settings.format)) return;
    const controller = new AbortController();
    running.current = controller;
    setBusy(true);
    setError(null);
    try {
      const snapshot = structuredClone(settings);
      const artifact = await onExport(snapshot, controller.signal);
      if (controller.signal.aborted) return;
      if (artifact.blob.type !== PHOTO_EXPORT_MIME[snapshot.format])
        throw new Error("Unexpected export format");
      downloadPhotoBlob(artifact.blob, photoExportFilename(snapshot));
      onNotice(
        artifact.warnings?.length
          ? artifact.warnings.join(" ")
          : t("photoExport.completed", "Photo download started."),
      );
      onClose();
    } catch (failure) {
      if (!controller.signal.aborted && !isAbortProblem(failure))
        setError(
          localizeAPIProblem(
            failure,
            t,
            t("photoExport.failed", "Export failed. Your settings are kept; try again."),
          ),
        );
    } finally {
      if (running.current === controller) {
        running.current = null;
        setBusy(false);
      }
    }
  };

  const qualityPercent = Math.round(settings.quality * 100);

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next && !busy) onClose();
      }}
      title={t("photoExport.title", "Export photo")}
      description={sourceLabel}
      dismissible={!busy}
      error={error ? <Alert tone="danger">{error}</Alert> : undefined}
      primaryAction={{
        label: busy ? t("photoExport.exporting", "Exporting…") : t("photoExport.confirm", "Export"),
        onClick: () => void submit(),
        pending: busy,
        disabled: !formats.includes(settings.format),
      }}
    >
      <fieldset disabled={busy} className="flex min-w-0 flex-col gap-4">
        <Field label={t("photoExport.format", "Format")}>
          <Select
            value={settings.format}
            disabled={busy}
            options={formats.map((format) => ({ value: format, label: format.toUpperCase() }))}
            onValueChange={(value) => {
              const format = formats.find((candidate) => candidate === value);
              if (format) onChange({ ...settings, format });
            }}
          />
        </Field>
        {settings.format !== "png" && (
          <Field label={t("photoExport.quality", "Quality")} hint={`${qualityPercent}%`}>
            <Slider
              min={1}
              max={100}
              value={qualityPercent}
              disabled={busy}
              onValueChange={(value) => onChange({ ...settings, quality: value / 100 })}
            />
          </Field>
        )}
        <Field label={t("photoExport.size", "Size")}>
          <Select
            value={settings.sizeMode.kind}
            disabled={busy}
            options={[
              { value: "original", label: t("photoExport.maximum", "Maximum available") },
              {
                value: "percent",
                label: t("photoExport.percent", "Percent"),
                disabled: !dimensions,
              },
              { value: "longEdge", label: t("photoExport.longEdge", "Long edge") },
            ]}
            onValueChange={(value) =>
              onChange({
                ...settings,
                sizeMode:
                  value === "percent"
                    ? { kind: "percent", percent: 50 }
                    : value === "longEdge"
                      ? { kind: "longEdge", longEdge: dimensions ? Math.min(2048, longEdge) : 2048 }
                      : { kind: "original" },
              })
            }
          />
        </Field>
        {settings.sizeMode.kind === "percent" && (
          <Field label={t("photoExport.scale", "Scale (%)")}>
            <Input
              type="number"
              min={1}
              max={100}
              value={settings.sizeMode.percent}
              onChange={(event) =>
                onChange({
                  ...settings,
                  sizeMode: {
                    kind: "percent",
                    percent: Math.min(100, Math.max(1, Number(event.target.value) || 1)),
                  },
                })
              }
            />
          </Field>
        )}
        {settings.sizeMode.kind === "longEdge" && (
          <Field label={t("photoExport.longEdgePx", "Long edge (px)")}>
            <Input
              type="number"
              min={1}
              max={dimensions ? longEdge : 60000}
              value={settings.sizeMode.longEdge}
              onChange={(event) =>
                onChange({
                  ...settings,
                  sizeMode: {
                    kind: "longEdge",
                    longEdge: Math.min(
                      dimensions ? longEdge : 60000,
                      Math.max(1, Number(event.target.value) || 1),
                    ),
                  },
                })
              }
            />
          </Field>
        )}
        <Field label={t("photoExport.filename", "File name")}>
          <Input
            value={settings.filename}
            onChange={(event) => onChange({ ...settings, filename: event.target.value })}
          />
        </Field>
      </fieldset>
      <div className="mt-4 flex flex-col gap-2" aria-live="polite">
        <DefinitionList
          labelWidth={128}
          items={[
            {
              label: t("photoExport.output", "Estimated output"),
              value: dimensions
                ? `${dimensions.width} × ${dimensions.height}`
                : t("photoExport.sourceSize", "Source dimensions"),
            },
            {
              label: t("photoExport.filename", "File name"),
              value: (
                <span className="font-mono text-mono break-all">
                  {photoExportFilename(settings)}
                </span>
              ),
            },
          ]}
        />
        <p className="text-caption text-fg-subtle">{metadataNote}</p>
      </div>
    </Dialog>
  );
}
