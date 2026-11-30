import { Checkbox } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";
import { storageRiskLabel } from "../model/storageRiskCopy";

/**
 * The shared risk review: the risks the Server's assessment reported for this
 * exact target, acknowledged for this one command. The parent resets `checked`
 * whenever the assessment token changes, because an acknowledgement never
 * outlives the facts it was given for.
 */
export function StorageRiskConfirmation({
  risks,
  checked,
  onChange,
  disabled = false,
}: {
  risks: readonly string[];
  checked: boolean;
  onChange: (checked: boolean) => void;
  disabled?: boolean;
}) {
  const { t } = useI18n();

  if (risks.length === 0) return null;

  return (
    <div className="flex flex-col gap-3 rounded-lg border border-border bg-bg-sunken p-3">
      <ul className="flex flex-col gap-1 text-body">
        {risks.map((risk) => (
          <li key={risk}>{storageRiskLabel(risk, t)}</li>
        ))}
      </ul>
      <Checkbox
        checked={checked}
        onCheckedChange={onChange}
        disabled={disabled}
        label={t("manage.repositories.createRiskConfirmationTitle", "Acknowledge storage risks")}
        description={t(
          "manage.repositories.createRiskConfirmationDescription",
          "Lumilio reviewed this exact target. Acknowledge the risks above for this action only; a changed disk or folder asks again.",
        )}
      />
    </div>
  );
}
