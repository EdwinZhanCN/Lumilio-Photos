import { Disclosure } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n";
import { getFormatGroups } from "../../model/accept-file-extensions.ts";

/** The formats the Server accepts, grouped by kind, folded away until asked for. */
export default function SupportedFormats() {
  const { t } = useI18n();
  const labels: Record<string, string> = {
    Photos: t("upload.formats.photos", "Photos"),
    "RAW Formats": t("upload.formats.raw", "RAW"),
    Videos: t("upload.formats.videos", "Videos"),
    Audio: t("upload.formats.audio", "Audio"),
  };

  return (
    <Disclosure title={t("upload.formats.title", "Supported formats")}>
      <div className="flex flex-col gap-3 pt-1">
        {getFormatGroups().map((group) => (
          <section key={group.category} className="flex flex-col gap-1">
            <h3 className="text-label text-fg-subtle">
              {labels[group.category] ?? group.category}
            </h3>
            <p className="font-mono text-mono text-fg-muted">
              {group.formats.map((format) => format.ext).join(" ")}
            </p>
          </section>
        ))}
      </div>
    </Disclosure>
  );
}
