import React from "react";
import { Drawer, Button } from "@lumilio/ui";
import { SidePanel } from "@/components/page";
import { useI18n } from "@/lib/i18n";
import type { StudioEditAdjustments } from "../../model/editTypes";
import type { AdjustmentKey } from "../../model/developConfig";
import type { CanvasSpec } from "../../model/canvasSpec";
import type { Layer } from "../../model/layers";
import { DevelopSections } from "./develop/DevelopSections";
import { FramePanel } from "./frame/FramePanel";
import { TextPanel } from "./text/TextPanel";
import { CropPanel } from "./crop/CropPanel";
import { InfoPanel } from "./InfoPanel";
import type { AssetExifRow } from "./exifRows";
import { viewLabel } from "./ToolRail";
import type { DepthStatus } from "./StudioEditor";

export type EditorTab = "develop" | "crop" | "frame" | "text";

/** What the docked panel can show: a tool's properties, or the asset's facts. */
export type PanelView = EditorTab | "info";

type EditorPanelProps = {
  adjustments: StudioEditAdjustments;
  onAdjustmentChange: (key: AdjustmentKey, value: number) => void;
  onGeometryChange: (
    key: "rotation" | "flipHorizontal" | "flipVertical",
    value: number | boolean,
  ) => void;
  onResetAll: () => void;

  canvas: CanvasSpec | null;
  layers: readonly Layer[];
  activeTemplateId: string | null;
  templatePreviews: ReadonlyMap<string, string>;
  exifAvailable: boolean;
  selectedLayerId: string | null;
  onApplyTemplate: (templateId: string) => void;
  onClearTemplate: () => void;
  onCanvasChange: (next: CanvasSpec) => void;
  onLayersChange: (next: Layer[]) => void;
  onSelectLayer: (layerId: string | null) => void;

  cropAspectKey: string;
  onCropAspectChange: (key: string) => void;
  onResetCrop: () => void;

  depthStatus: DepthStatus;
  depthFeather: number;
  depthUnavailableReason?: string;
  onGenerateDepth: () => void;
  onDepthFeatherChange: (value: number) => void;

  disabled?: boolean;

  /** The view the panel shows. */
  view: PanelView;
  info: {
    fileName: string | null;
    sizeText: string | null;
    dimensionsText: string | null;
    typeText: string | null;
    exifRows: AssetExifRow[];
  };
  open: boolean;
  /** Below `md` the panel is a bottom sheet instead of a docked column. */
  narrow: boolean;
  onOpenChange: (open: boolean) => void;
};

/**
 * The editor's properties panel: develop adjustments, crop, frame presets,
 * text layers, or the asset's facts, under one shell.
 *
 * Develop transforms the photo's pixels; frame and text compose around and on
 * top of the result. They are separate tools because they are separate stages
 * of the pipeline, and because a preset writes to both the canvas and the layer
 * stack, so a person who has just applied one needs to find both halves.
 *
 * Wide screens dock it as a 360 px {@link SidePanel} that pushes the canvas;
 * narrow screens raise the same content as a bottom sheet.
 */
export function EditorPanel(props: EditorPanelProps): React.JSX.Element | null {
  const { t } = useI18n();
  const { view, disabled = false, open, narrow, onOpenChange } = props;
  const title = viewLabel(t, view);

  const body = (
    <div className="flex flex-col gap-3">
      {view === "develop" ? (
        <>
          {narrow ? (
            <Button
              variant="ghost"
              className="self-start"
              disabled={disabled}
              onClick={props.onResetAll}
            >
              {t("studio.develop.resetAll", { defaultValue: "Reset all adjustments" })}
            </Button>
          ) : null}
          <DevelopSections
            adjustments={props.adjustments}
            disabled={disabled}
            onAdjustmentChange={props.onAdjustmentChange}
            onGeometryChange={props.onGeometryChange}
          />
          <p className="text-caption text-fg-subtle">
            {t("studio.develop.hint", { defaultValue: "Double-click to reset" })}
          </p>
        </>
      ) : null}
      {view === "crop" ? (
        <CropPanel
          aspectKey={props.cropAspectKey}
          onAspectChange={props.onCropAspectChange}
          onReset={props.onResetCrop}
          disabled={disabled}
        />
      ) : null}
      {view === "frame" ? (
        <FramePanel
          canvas={props.canvas}
          activeTemplateId={props.activeTemplateId}
          templatePreviews={props.templatePreviews}
          exifAvailable={props.exifAvailable}
          disabled={disabled}
          onApplyTemplate={props.onApplyTemplate}
          onClearTemplate={props.onClearTemplate}
          onCanvasChange={props.onCanvasChange}
        />
      ) : null}
      {view === "text" ? (
        <TextPanel
          layers={props.layers}
          selectedLayerId={props.selectedLayerId}
          disabled={disabled}
          onSelectLayer={props.onSelectLayer}
          onLayersChange={props.onLayersChange}
          depthStatus={props.depthStatus}
          depthFeather={props.depthFeather}
          depthUnavailableReason={props.depthUnavailableReason}
          onGenerateDepth={props.onGenerateDepth}
          onDepthFeatherChange={props.onDepthFeatherChange}
        />
      ) : null}
      {view === "info" ? <InfoPanel {...props.info} /> : null}
    </div>
  );

  if (narrow) {
    return (
      <Drawer open={open} onOpenChange={onOpenChange} side="bottom" title={title}>
        {body}
      </Drawer>
    );
  }
  if (!open) return null;

  return (
    <SidePanel
      onMedia
      width={360}
      title={title}
      onClose={() => onOpenChange(false)}
      aria-label={title}
      actions={
        view === "develop" ? (
          <Button variant="ghost" size="sm" disabled={disabled} onClick={props.onResetAll}>
            {t("studio.develop.reset", { defaultValue: "Reset" })}
          </Button>
        ) : undefined
      }
    >
      {body}
    </SidePanel>
  );
}
