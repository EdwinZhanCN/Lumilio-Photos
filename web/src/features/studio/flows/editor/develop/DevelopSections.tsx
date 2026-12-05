import React from "react";
import { FlipHorizontal2, FlipVertical2, RotateCcw, RotateCw } from "lucide-react";
import { IconButton } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n";
import { DEFAULT_STUDIO_ADJUSTMENTS, type StudioEditAdjustments } from "../../../model/editTypes";
import {
  DEVELOP_GROUPS,
  isGeometryModified,
  isGroupModified,
  type AdjustmentKey,
} from "../../../model/developConfig";
import { PanelSection } from "../PanelSection";
import { SliderRow } from "./SliderRow";

type DevelopSectionsProps = {
  adjustments: StudioEditAdjustments;
  disabled?: boolean;
  onAdjustmentChange: (key: AdjustmentKey, value: number) => void;
  onGeometryChange: (
    key: "rotation" | "flipHorizontal" | "flipVertical",
    value: number | boolean,
  ) => void;
};

/**
 * The develop adjustments: geometry plus the light/color/detail slider groups.
 *
 * Panel chrome (header, footer) belongs to {@link EditorPanel}; this renders
 * only the sections so Crop, Frame and Text can sit beside it under the same
 * shell.
 */
export function DevelopSections({
  adjustments,
  disabled = false,
  onAdjustmentChange,
  onGeometryChange,
}: DevelopSectionsProps): React.JSX.Element {
  const { t } = useI18n();
  const groupTitles: Record<string, string> = {
    light: t("studio.develop.light", { defaultValue: "Light" }),
    color: t("studio.develop.color", { defaultValue: "Color" }),
    detail: t("studio.develop.detail", { defaultValue: "Detail" }),
  };

  return (
    <>
      <PanelSection
        title={t("studio.develop.geometry", { defaultValue: "Geometry" })}
        modified={isGeometryModified(adjustments)}
        defaultOpen
      >
        <div className="grid grid-cols-4 gap-2">
          <IconButton
            variant="outline"
            className="w-full"
            icon={<RotateCcw />}
            label={t("studio.develop.rotateLeft", { defaultValue: "Rotate left" })}
            disabled={disabled}
            onClick={() => onGeometryChange("rotation", (adjustments.rotation - 90 + 360) % 360)}
          />
          <IconButton
            variant="outline"
            className="w-full"
            icon={<RotateCw />}
            label={t("studio.develop.rotateRight", { defaultValue: "Rotate right" })}
            disabled={disabled}
            onClick={() => onGeometryChange("rotation", (adjustments.rotation + 90) % 360)}
          />
          <IconButton
            variant="outline"
            className="w-full"
            icon={<FlipHorizontal2 />}
            label={t("studio.develop.flipHorizontal", { defaultValue: "Flip horizontal" })}
            pressed={adjustments.flipHorizontal}
            disabled={disabled}
            onClick={() => onGeometryChange("flipHorizontal", !adjustments.flipHorizontal)}
          />
          <IconButton
            variant="outline"
            className="w-full"
            icon={<FlipVertical2 />}
            label={t("studio.develop.flipVertical", { defaultValue: "Flip vertical" })}
            pressed={adjustments.flipVertical}
            disabled={disabled}
            onClick={() => onGeometryChange("flipVertical", !adjustments.flipVertical)}
          />
        </div>
        <div className="mt-2 flex items-center justify-between text-caption text-fg-subtle">
          <span>{t("studio.develop.rotation", { defaultValue: "Rotation" })}</span>
          <span className="tabular-nums">{adjustments.rotation}°</span>
        </div>
      </PanelSection>

      {DEVELOP_GROUPS.map((group) => (
        <PanelSection
          key={group.id}
          title={groupTitles[group.id] ?? group.title}
          modified={isGroupModified(group, adjustments)}
          defaultOpen={group.id !== "detail"}
        >
          {group.controls.map((control) => (
            <SliderRow
              key={control.key}
              control={control}
              value={adjustments[control.key]}
              defaultValue={DEFAULT_STUDIO_ADJUSTMENTS[control.key]}
              disabled={disabled}
              onChange={(v) => onAdjustmentChange(control.key, v)}
            />
          ))}
        </PanelSection>
      ))}
    </>
  );
}
