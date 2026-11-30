import React, { useState } from "react";
import { Navigate, useNavigate } from "react-router-dom";
import { Alert, Button, Field, PasswordInput } from "@lumilio/ui";
import { $api } from "@/lib/http-commons/queryClient";
import { localizeProblem } from "@/lib/http-commons/problem";
import { useI18n } from "@/lib/i18n.tsx";
import { EntryShell } from "../../components/EntryShell.tsx";
import { useAuth } from "../../state/useAuth.ts";
import { takeRequiredPasswordChangeChallenge } from "../../state/passwordChangeChallenge.ts";
import { usePasswordConfirmation } from "../../hooks/usePasswordConfirmation.ts";
import {
  PASSWORD_HINT,
  PASSWORD_MAX_LENGTH,
  PASSWORD_MIN_LENGTH,
  PASSWORD_PATTERN,
} from "../../model/credentialPolicy.ts";

export default function RequiredPasswordChangeFlow(): React.ReactNode {
  const { t } = useI18n();
  const { completeAuth } = useAuth();
  const navigate = useNavigate();
  const [challenge] = useState(takeRequiredPasswordChangeChallenge);
  const mutation = $api.useMutation("post", "/api/v1/auth/password-change/complete");
  const [newPassword, setNewPassword] = useState("");
  const [confirmPassword, setConfirmPassword] = useState("");
  const [error, setError] = useState<string | null>(null);

  const mismatch = t("auth.requiredPasswordChange.mismatch", "Passwords must match exactly.");
  const confirmRef = usePasswordConfirmation(newPassword, confirmPassword, mismatch);

  if (!challenge?.passwordChangeToken) {
    return <Navigate to="/login" replace />;
  }

  const submit = async (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setError(null);
    if (confirmRef.current && !confirmRef.current.checkValidity()) {
      confirmRef.current.reportValidity();
      return;
    }
    try {
      const response = await mutation.mutateAsync({
        body: {
          password_change_token: challenge.passwordChangeToken,
          new_password: newPassword,
        },
      });
      await completeAuth(response);
      void navigate(challenge.redirectTo || "/", { replace: true });
    } catch (cause) {
      setError(
        localizeProblem(
          cause,
          t,
          t("auth.requiredPasswordChange.error", "Unable to set the new password."),
        ),
      );
    }
  };

  return (
    <EntryShell
      title={t("auth.requiredPasswordChange.title", "Choose a new password")}
      description={
        <>
          {t(
            "auth.requiredPasswordChange.description",
            "Your temporary password was accepted. Set a permanent password before continuing.",
          )}
          {challenge.username ? (
            <span className="mt-1 block font-medium text-fg">{challenge.username}</span>
          ) : null}
        </>
      }
    >
      <form className="flex flex-col gap-4" onSubmit={submit}>
        <Field
          label={t("auth.requiredPasswordChange.newPassword", "New password")}
          hint={t("auth.requiredPasswordChange.passwordHint", PASSWORD_HINT)}
          required
        >
          <PasswordInput
            value={newPassword}
            onChange={(event) => setNewPassword(event.target.value)}
            minLength={PASSWORD_MIN_LENGTH}
            maxLength={PASSWORD_MAX_LENGTH}
            pattern={PASSWORD_PATTERN}
            autoComplete="new-password"
          />
        </Field>
        <Field
          label={t("auth.requiredPasswordChange.confirmPassword", "Confirm new password")}
          required
        >
          <PasswordInput
            ref={confirmRef}
            value={confirmPassword}
            onChange={(event) => setConfirmPassword(event.target.value)}
            autoComplete="new-password"
          />
        </Field>
        {error ? <Alert tone="danger">{error}</Alert> : null}
        <Button type="submit" variant="ink" fullWidth pending={mutation.isPending}>
          {t("auth.requiredPasswordChange.submit", "Set password and continue")}
        </Button>
      </form>
    </EntryShell>
  );
}
