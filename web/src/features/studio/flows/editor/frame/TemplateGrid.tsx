import React from "react";
import type { TFunction } from "i18next";
import { cx } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n";
import type { FrameTemplate, TemplateFamily } from "../../../modules/frame/frameTemplate";
import { templateName } from "./templateName";

type TemplateGridProps = {
  templates: readonly FrameTemplate[];
  activeTemplateId: string | null;
  previews: ReadonlyMap<string, string>;
  disabled?: boolean;
  onSelect: (templateId: string) => void;
};

/** Spelled out so the i18n extractor can see the keys; it cannot read a computed one. */
function familyLabel(t: TFunction, family: TemplateFamily): string {
  switch (family) {
    case "bar":
      return t("studio.frame.family.bar", { defaultValue: "Info bar" });
    case "margin":
      return t("studio.frame.family.margin", { defaultValue: "Margin" });
    case "editorial":
      return t("studio.frame.family.editorial", { defaultValue: "Editorial" });
    case "overlay":
      return t("studio.frame.family.overlay", { defaultValue: "On photo" });
    case "dual":
      return t("studio.frame.family.dual", { defaultValue: "Dual mark" });
    case "vertical":
      return t("studio.frame.family.vertical", { defaultValue: "Vertical" });
  }
}

const FAMILY_ORDER: TemplateFamily[] = [
  "bar",
  "margin",
  "editorial",
  "overlay",
  "dual",
  "vertical",
];

/**
 * Templates grouped by family, each showing a rendered preview of this photo.
 *
 * A name alone cannot convey what a preset does, and these presets differ
 * mostly in layout, so the preview is the control and the label is the caption.
 * The selected preset takes the accent ring.
 */
export function TemplateGrid({
  templates,
  activeTemplateId,
  previews,
  disabled = false,
  onSelect,
}: TemplateGridProps): React.JSX.Element {
  const { t } = useI18n();

  const byFamily = new Map<TemplateFamily, FrameTemplate[]>();
  for (const template of templates) {
    const bucket = byFamily.get(template.family);
    if (bucket) bucket.push(template);
    else byFamily.set(template.family, [template]);
  }

  return (
    <div className="flex flex-col gap-4">
      {FAMILY_ORDER.filter((family) => byFamily.has(family)).map((family) => {
        const label = familyLabel(t, family);
        return (
          <div key={family} role="group" aria-label={label} className="flex flex-col gap-2">
            <h4 className="text-label text-fg-subtle">{label}</h4>
            <div className="grid grid-cols-2 gap-2">
              {byFamily.get(family)!.map((template) => {
                const preview = previews.get(template.id);
                const active = template.id === activeTemplateId;
                return (
                  <button
                    key={template.id}
                    type="button"
                    onClick={() => onSelect(template.id)}
                    disabled={disabled}
                    aria-pressed={active}
                    className={cx(
                      "flex cursor-pointer flex-col gap-1 rounded-sm text-left disabled:cursor-default disabled:opacity-50",
                      "transition-[box-shadow] duration-fast ease-enter",
                      active ? "ring-2 ring-accent ring-offset-2 ring-offset-media-panel" : "",
                    )}
                  >
                    <span className="grid aspect-[4/3] w-full place-items-center overflow-hidden rounded-sm bg-media-surround">
                      {preview ? (
                        <img
                          src={preview}
                          alt=""
                          className="size-full object-contain"
                          draggable={false}
                        />
                      ) : null}
                    </span>
                    <span
                      className={cx(
                        "truncate text-caption",
                        active ? "font-medium text-fg" : "text-fg-muted",
                      )}
                    >
                      {templateName(t, template)}
                    </span>
                  </button>
                );
              })}
            </div>
          </div>
        );
      })}
    </div>
  );
}
