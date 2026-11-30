import { ProgressBar } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";
import { passwordStrength } from "../model/passwordStrength.ts";

/** A straight bar and a word under a new-password field. Nothing before typing. */
export function PasswordStrength({ value }: { value: string }) {
  const { t } = useI18n();
  if (!value) return null;
  const score = passwordStrength(value);
  const labels = [
    t("auth.passwordStrength.tooShort", "Too short"),
    t("auth.passwordStrength.weak", "Weak"),
    t("auth.passwordStrength.fair", "Fair"),
    t("auth.passwordStrength.good", "Good"),
    t("auth.passwordStrength.strong", "Strong"),
  ];
  return (
    <div className="flex items-center gap-3">
      <ProgressBar
        value={score}
        max={4}
        className="flex-1"
        aria-label={t("auth.passwordStrength.label", "Password strength")}
      />
      <span className="w-16 text-right text-caption text-fg-muted">{labels[score]}</span>
    </div>
  );
}
