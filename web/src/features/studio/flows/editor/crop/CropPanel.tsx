import React from "react";
import { RotateCcw } from "lucide-react";
import { Button, Field, Select } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n";
import { ASPECT_PRESETS } from "../../../modules/crop/cropMath";

type CropPanelProps = {
  aspectKey: string;
  onAspectChange: (key: string) => void;
  onReset: () => void;
  disabled?: boolean;
};

/**
 * Crop controls: aspect-ratio presets and reset. The crop box itself is dragged
 * on the photo via {@link CropOverlay}; this panel only picks the constraint.
 */
export function CropPanel({
  aspectKey,
  onAspectChange,
  onReset,
  disabled = false,
}: CropPanelProps): React.JSX.Element {
  const { t } = useI18n();
  const named: Record<string, string> = {
    free: t("studio.crop.free", { defaultValue: "Free" }),
    original: t("studio.crop.original", { defaultValue: "Original" }),
  };

  return (
    <div className="flex flex-col gap-3">
      <Field
        label={t("studio.crop.aspect", { defaultValue: "Aspect ratio" })}
        hint={t("studio.crop.hint", {
          defaultValue: "Drag the handles on the photo to set the crop.",
        })}
      >
        <Select
          value={aspectKey}
          disabled={disabled}
          onValueChange={onAspectChange}
          options={ASPECT_PRESETS.map((preset) => ({
            value: preset.key,
            label: named[preset.key] ?? preset.label,
          }))}
        />
      </Field>
      <Button
        variant="ghost"
        leadingIcon={<RotateCcw />}
        disabled={disabled}
        onClick={onReset}
        className="self-start"
      >
        {t("studio.crop.reset", { defaultValue: "Reset crop" })}
      </Button>
    </div>
  );
}
