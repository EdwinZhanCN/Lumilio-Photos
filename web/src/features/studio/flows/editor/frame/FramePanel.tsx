import React from "react";
import { Button, SegmentedControl } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n";
import {
  DEFAULT_CANVAS,
  DEFAULT_FROSTED_BACKGROUND,
  type CanvasBackground,
  type CanvasSpec,
} from "../../../model/canvasSpec";
import { FRAME_TEMPLATES } from "../../../modules/frame/frameTemplates";
import { PanelSection } from "../PanelSection";
import { CanvasControls } from "./CanvasControls";
import { TemplateGrid } from "./TemplateGrid";

type FramePanelProps = {
  canvas: CanvasSpec | null;
  /** Template whose layers are currently on the photo, if any. */
  activeTemplateId: string | null;
  /** Preview images keyed by template id; absent entries render as empty frames. */
  templatePreviews: ReadonlyMap<string, string>;
  /** EXIF-driven templates need a matched camera to say anything. */
  exifAvailable: boolean;
  disabled?: boolean;
  onApplyTemplate: (templateId: string) => void;
  onClearTemplate: () => void;
  onCanvasChange: (next: CanvasSpec) => void;
};

/**
 * Frame: pick a preset, or build a border by hand.
 *
 * The two sections are the same underlying model. A template writes a canvas
 * and a set of layers; the border controls edit that canvas directly. Applying
 * a template and then adjusting its border is therefore not a special case,
 * it is the only case.
 */
export function FramePanel({
  canvas,
  activeTemplateId,
  templatePreviews,
  exifAvailable,
  disabled = false,
  onApplyTemplate,
  onClearTemplate,
  onCanvasChange,
}: FramePanelProps): React.JSX.Element {
  const { t } = useI18n();
  const effectiveCanvas = canvas ?? DEFAULT_CANVAS;

  const setBackground = (background: CanvasBackground) =>
    onCanvasChange({ ...effectiveCanvas, background });

  const chooseBackground = (kind: string) => {
    if (kind === "solid") setBackground({ kind: "solid", color: "#ffffff" });
    else if (kind === "gradient")
      setBackground({ kind: "gradient", from: "#ffffff", to: "#d4d4d4", angle: 180 });
    else if (kind === "frosted") setBackground({ ...DEFAULT_FROSTED_BACKGROUND });
  };

  return (
    <>
      <PanelSection
        title={t("studio.frame.templates", { defaultValue: "Presets" })}
        modified={activeTemplateId !== null}
        defaultOpen
      >
        <div className="flex flex-col gap-3">
          {!exifAvailable ? (
            <p className="text-caption text-fg-subtle">
              {t("studio.frame.noExif", {
                defaultValue:
                  "This photo has no camera EXIF, so presets that print camera details will come out sparse.",
              })}
            </p>
          ) : null}
          <TemplateGrid
            templates={FRAME_TEMPLATES}
            activeTemplateId={activeTemplateId}
            previews={templatePreviews}
            disabled={disabled}
            onSelect={onApplyTemplate}
          />
          {activeTemplateId ? (
            <Button
              variant="ghost"
              className="self-start"
              onClick={onClearTemplate}
              disabled={disabled}
            >
              {t("studio.frame.clear", { defaultValue: "Remove frame" })}
            </Button>
          ) : null}
        </div>
      </PanelSection>

      <PanelSection
        title={t("studio.frame.border", { defaultValue: "Border" })}
        modified={canvas !== null}
      >
        <div className="flex flex-col gap-2">
          <SegmentedControl
            aria-label={t("studio.frame.background", { defaultValue: "Background" })}
            value={effectiveCanvas.background.kind}
            disabled={disabled}
            onValueChange={chooseBackground}
            options={[
              { value: "solid", label: t("studio.frame.solid", { defaultValue: "Solid" }) },
              {
                value: "gradient",
                label: t("studio.frame.gradient", { defaultValue: "Gradient" }),
              },
              { value: "frosted", label: t("studio.frame.frosted", { defaultValue: "Frosted" }) },
            ]}
          />
          <CanvasControls canvas={effectiveCanvas} disabled={disabled} onChange={onCanvasChange} />
        </div>
      </PanelSection>
    </>
  );
}
