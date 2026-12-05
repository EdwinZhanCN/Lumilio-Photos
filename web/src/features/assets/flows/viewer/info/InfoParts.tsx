import { useEffect, useState, type ReactNode } from "react";
import { Textarea } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";
import type { Asset } from "@/lib/http-commons";

/** A labelled block of the info panel: the label is an archive label, the content is free. */
export function InfoSection({
  label,
  trailing,
  children,
  id,
}: {
  label: ReactNode;
  /** A quiet fact or control at the end of the label line. */
  trailing?: ReactNode;
  children: ReactNode;
  id?: string;
}) {
  return (
    <section aria-labelledby={id} className="flex flex-col gap-2">
      <div className="flex min-h-6 items-center justify-between gap-2">
        <h3 id={id} className="min-w-0 truncate text-label text-fg-subtle">
          {label}
        </h3>
        {trailing}
      </div>
      {children}
    </section>
  );
}

/** Measurements of the file or the capture, drawn as strips inside one hairline outline. */
export function MeasureBox({ children }: { children: ReactNode }) {
  return (
    <div className="flex flex-col gap-3 rounded-lg border border-border p-3 [&>*+*]:border-t [&>*+*]:border-border [&>*+*]:pt-3">
      {children}
    </div>
  );
}

/** The file's name, and when it was made, as the panel's first lines. */
export function AssetInfoHeader({ asset, time }: { asset: Asset; time: string }) {
  const { t } = useI18n();
  return (
    <div className="flex flex-col gap-0.5">
      <p className="text-body font-medium break-all">
        {asset.original_filename || t("assets.fullScreenBasicInfo.unknown_file")}
      </p>
      {time ? <p className="text-body text-fg-muted">{time}</p> : null}
    </div>
  );
}

/** The description is edited where it is shown and saved when focus leaves it. */
export function DescriptionField({
  value,
  onCommit,
  disabled,
}: {
  value: string;
  onCommit: (next: string) => void;
  disabled?: boolean;
}) {
  const { t } = useI18n();
  const [draft, setDraft] = useState(value);
  useEffect(() => setDraft(value), [value]);
  return (
    <Textarea
      rows={3}
      maxLength={500}
      disabled={disabled}
      value={draft}
      aria-label={t("assets.basicInfo.description")}
      placeholder={t("assets.basicInfo.descriptionPlaceholder")}
      onChange={(event) => setDraft(event.target.value)}
      onBlur={() => {
        if (draft !== value) onCommit(draft);
      }}
    />
  );
}

/** Joins nothing: the make is dropped when the model already starts with it. */
export function cameraName(make?: string, model?: string): string | null {
  if (!model) return make || null;
  if (make && !model.toLowerCase().startsWith(make.toLowerCase())) return `${make} ${model}`;
  return model;
}

export function formatDuration(seconds?: number | null): string | null {
  if (!seconds || seconds <= 0) return null;
  const whole = Math.round(seconds);
  const h = Math.floor(whole / 3600);
  const m = Math.floor((whole % 3600) / 60);
  const s = String(whole % 60).padStart(2, "0");
  return h > 0 ? `${h}:${String(m).padStart(2, "0")}:${s}` : `${m}:${s}`;
}

/** The format of a file by its MIME type: "image/jpeg" becomes "JPEG". */
export function formatFromMime(mime?: string): string | null {
  const subtype = mime?.split("/")[1]?.split(";")[0]?.replace(/^x-/, "");
  return subtype ? subtype.toUpperCase() : null;
}
