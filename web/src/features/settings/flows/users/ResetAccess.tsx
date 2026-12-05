import { useState } from "react";
import { Alert, Button, ConfirmDialog } from "@lumilio/ui";
import { Group, Row } from "@/components/ledger";
import { copyText } from "@/lib/clipboard";
import { localizeProblem } from "@/lib/http-commons/problem";
import { useI18n } from "@/lib/i18n.tsx";
import { useResetUserAccess, type ManagedUserDTO } from "@/features/users";
import type { ResetAccessState } from "../../model/userEditor";

interface ResetAccessProps {
  user: ManagedUserDTO;
  isCurrentUser: boolean;
}

/** Issue a temporary password and clear every sign-in factor, for an account that lost access. */
export function ResetAccess({ user, isCurrentUser }: ResetAccessProps) {
  const { t } = useI18n();
  const resetAccess = useResetUserAccess();
  const [confirming, setConfirming] = useState(false);
  const [result, setResult] = useState<ResetAccessState>(null);
  const [copied, setCopied] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const reset = async () => {
    if (!user.user_id || isCurrentUser) return;
    setError(null);
    setResult(null);
    setCopied(false);
    try {
      const response = await resetAccess.mutateAsync({ params: { path: { id: user.user_id } } });
      if (!response.temporary_password) throw new Error("Failed to reset access.");
      setResult({
        temporaryPassword: response.temporary_password,
        clearedPasskeys: response.cleared_passkeys ?? true,
        clearedTotp: response.cleared_totp ?? true,
      });
      setConfirming(false);
    } catch (cause) {
      setError(
        localizeProblem(cause, t, t("settings.users.resetAccessError", "Failed to reset access.")),
      );
    }
  };

  const copy = async () => {
    if (!result) return;
    try {
      await copyText(result.temporaryPassword);
      setCopied(true);
    } catch {
      setCopied(false);
      setError(t("common.copyFailed", "Copy failed."));
    }
  };

  return (
    <div className="flex flex-col gap-2">
      <Group>
        <Row
          name={t("settings.users.resetAccessTitle", "Reset access")}
          description={
            isCurrentUser
              ? t(
                  "settings.users.resetAccessUnavailable",
                  "This action is unavailable for your own account.",
                )
              : t(
                  "settings.users.resetAccessScope",
                  "Use this when an account owner has lost access to every sign-in factor.",
                )
          }
          action={
            <Button
              size="sm"
              disabled={isCurrentUser || !user.user_id}
              onClick={() => setConfirming(true)}
            >
              {t("settings.users.resetAccess", "Reset access")}
            </Button>
          }
        />
      </Group>
      {error && !confirming ? <Alert tone="danger">{error}</Alert> : null}
      {result ? (
        <Alert
          tone="warning"
          title={t("settings.users.resetAccessPanelTitle", "Temporary password")}
          action={
            <Button size="sm" onClick={() => void copy()}>
              {copied ? t("common.copied", "Copied") : t("common.copy", "Copy")}
            </Button>
          }
        >
          <p>
            {t(
              "settings.users.resetAccessPanelBody",
              "Share this once through a secure channel. Passkeys, TOTP, and recovery codes were cleared.",
            )}
          </p>
          <code className="mt-1 block font-mono text-mono break-all">
            {result.temporaryPassword}
          </code>
        </Alert>
      ) : null}
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t("settings.users.resetAccessConfirmTitle", {
          defaultValue: "Reset access for {{name}}?",
          name: user.display_name || user.username,
        })}
        description={t(
          "settings.users.resetAccessHint",
          "Generate a temporary password and clear every MFA factor for this user.",
        )}
        confirmLabel={t("settings.users.resetAccessConfirm", {
          defaultValue: "Reset access for {{name}}",
          name: user.display_name || user.username,
        })}
        tone="danger"
        pending={resetAccess.isPending}
        onConfirm={() => void reset()}
        error={error ? <Alert tone="danger">{error}</Alert> : undefined}
      />
    </div>
  );
}
