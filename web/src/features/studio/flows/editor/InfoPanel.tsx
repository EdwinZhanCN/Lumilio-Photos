import React from "react";
import type { TFunction } from "i18next";
import { DefinitionList } from "@/components/ledger";
import { useI18n } from "@/lib/i18n";
import type { AssetExifRow, ExifRowKey } from "./exifRows";

type InfoPanelProps = {
  fileName: string | null;
  sizeText: string | null;
  dimensionsText: string | null;
  typeText: string | null;
  exifRows: AssetExifRow[];
};

/** Spelled out so the i18n extractor can see the keys; it cannot read a computed one. */
function exifLabel(t: TFunction, key: ExifRowKey): string {
  switch (key) {
    case "camera":
      return t("studio.info.camera", { defaultValue: "Camera" });
    case "lens":
      return t("studio.info.lens", { defaultValue: "Lens" });
    case "iso":
      return t("studio.info.iso", { defaultValue: "ISO" });
    case "aperture":
      return t("studio.info.aperture", { defaultValue: "Aperture" });
    case "shutter":
      return t("studio.info.shutter", { defaultValue: "Shutter" });
    case "focalLength":
      return t("studio.info.focalLength", { defaultValue: "Focal length" });
    case "captured":
      return t("studio.info.captured", { defaultValue: "Captured" });
  }
}

/** The asset's file facts and capture facts: a definition list in the docked panel. */
export function InfoPanel({
  fileName,
  sizeText,
  dimensionsText,
  typeText,
  exifRows,
}: InfoPanelProps): React.JSX.Element {
  const { t } = useI18n();
  return (
    <div className="flex flex-col gap-6">
      <section
        aria-label={t("studio.asset.file", { defaultValue: "File" })}
        className="flex flex-col gap-2"
      >
        <h3 className="text-label text-fg-subtle">
          {t("studio.asset.file", { defaultValue: "File" })}
        </h3>
        <DefinitionList
          items={[
            {
              label: t("studio.asset.name", { defaultValue: "Name" }),
              value: fileName ? <span className="font-mono text-mono">{fileName}</span> : null,
            },
            { label: t("studio.asset.size", { defaultValue: "Size" }), value: sizeText },
            {
              label: t("studio.asset.dim", { defaultValue: "Dimensions" }),
              value: dimensionsText ? <span className="tabular-nums">{dimensionsText}</span> : null,
            },
            { label: t("studio.asset.type", { defaultValue: "Type" }), value: typeText },
          ]}
        />
      </section>
      {exifRows.length > 0 ? (
        <section
          aria-label={t("studio.asset.exif", { defaultValue: "Capture" })}
          className="flex flex-col gap-2"
        >
          <h3 className="text-label text-fg-subtle">
            {t("studio.asset.exif", { defaultValue: "Capture" })}
          </h3>
          <DefinitionList
            items={exifRows.map((row) => ({
              label: exifLabel(t, row.key),
              value: row.value,
            }))}
          />
        </section>
      ) : null}
    </div>
  );
}
