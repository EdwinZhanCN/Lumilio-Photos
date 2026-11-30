import { Check } from "lucide-react";
import type { ReactNode } from "react";
import { Alert, Button } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";
import { localizeProblem } from "@/lib/http-commons/problem";

export interface SaveBarProps {
  dirty: boolean;
  saving: boolean;
  /** The last save succeeded and nothing has changed since. */
  saved?: boolean;
  /** Already localized failure copy owned by the caller. */
  localizedError?: string | null;
  /** A structured API Problem, localized here. */
  error?: unknown;
  canSave?: boolean;
  onSave: () => void;
  onReset: () => void;
  saveLabel?: string;
  /** A quiet action beside Reset, such as "Validate connection". */
  extra?: ReactNode;
}

/**
 * The commit row of a draft form: idle, dirty, submitting, failed with the
 * localized Problem, saved. Built from buttons; it never floats over content.
 */
export function SaveBar({
  dirty,
  saving,
  saved = false,
  localizedError,
  error,
  canSave,
  onSave,
  onReset,
  saveLabel,
  extra,
}: SaveBarProps) {
  const { t } = useI18n();
  const failure =
    localizedError ??
    (error ? localizeProblem(error, t, t("settings.section.saveFailed", "Save failed")) : null);

  return (
    <div className="flex flex-col gap-2">
      {failure ? <Alert tone="danger">{failure}</Alert> : null}
      <div className="flex flex-wrap items-center gap-2">
        <p role="status" className="mr-auto flex items-center gap-1.5 text-caption text-fg-muted">
          {saved && !dirty ? (
            <>
              <Check aria-hidden className="size-3.5" />
              {t("settings.section.saved", "Changes saved")}
            </>
          ) : dirty ? (
            t("settings.section.unsaved", "You have unsaved changes.")
          ) : null}
        </p>
        {extra}
        <Button variant="ghost" disabled={!dirty || saving} onClick={onReset}>
          {t("settings.section.reset", "Reset")}
        </Button>
        <Button variant="ink" pending={saving} disabled={!(canSave ?? dirty)} onClick={onSave}>
          {saveLabel ?? t("settings.section.save", "Save")}
        </Button>
      </div>
    </div>
  );
}
