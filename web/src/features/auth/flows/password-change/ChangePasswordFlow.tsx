import React, { useMemo, useState } from "react";
import { Link, useLocation } from "react-router-dom";
import { Alert, Button, Field, PasswordInput } from "@lumilio/ui";
import { EntryShell } from "../../components/EntryShell.tsx";
import { useI18n } from "@/lib/i18n.tsx";
import { localizeProblem } from "@/lib/http-commons/problem";
import { useSignOut } from "../sign-out/useSignOut.ts";
import { useChangeMyPassword } from "@/features/users";
import { usePasswordConfirmation } from "../../hooks/usePasswordConfirmation.ts";
import {
  PASSWORD_HINT,
  PASSWORD_MAX_LENGTH,
  PASSWORD_MIN_LENGTH,
  PASSWORD_PATTERN,
} from "../../model/credentialPolicy.ts";

type ReturnState = {
  from?: {
    pathname?: string;
    search?: string;
    hash?: string;
  };
};

export default function ChangePasswordFlow(): React.ReactNode {
  const { t } = useI18n();
  const signOut = useSignOut();
  const location = useLocation();
  const changePasswordMutation = useChangeMyPassword();
  const [currentPassword, setCurrentPassword] = useState("");
  const [newPassword, setNewPassword] = useState("");
  const [confirmPassword, setConfirmPassword] = useState("");
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const backTo = useMemo(() => {
    const from = (location.state as ReturnState | null)?.from;
    if (!from?.pathname) {
      return "/settings/account";
    }
    return `${from.pathname}${from.search ?? ""}${from.hash ?? ""}`;
  }, [location.state]);

  const confirmPasswordMessage = t("auth.changePassword.mismatch", {
    defaultValue: "Passwords must match exactly.",
  });
  const confirmPasswordRef = usePasswordConfirmation(
    newPassword,
    confirmPassword,
    confirmPasswordMessage,
  );
  const isBusy = changePasswordMutation.isPending;

  const handleSubmit = async (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setErrorMessage(null);

    if (confirmPasswordRef.current && !confirmPasswordRef.current.checkValidity()) {
      confirmPasswordRef.current.reportValidity();
      return;
    }

    try {
      await changePasswordMutation.mutateAsync({
        body: {
          current_password: currentPassword,
          new_password: newPassword,
        },
      });
    } catch (error) {
      setErrorMessage(
        localizeProblem(
          error,
          t,
          t("auth.changePassword.error", {
            defaultValue: "Failed to change password.",
          }),
        ),
      );
      return;
    }

    await signOut();
  };

  return (
    <EntryShell
      title={t("auth.changePassword.pageTitle", { defaultValue: "Change your password" })}
      description={t("auth.changePassword.pageSubtitle", {
        defaultValue:
          "After changing your password, you will be signed out and need to log in again with the new password.",
      })}
    >
      <form className="flex flex-col gap-4" onSubmit={handleSubmit}>
        <Field
          label={t("auth.changePassword.currentPassword", { defaultValue: "Current password" })}
          hint={t("auth.changePassword.currentPasswordHint", {
            defaultValue: "Enter your existing password to verify your identity.",
          })}
          required
        >
          <PasswordInput
            value={currentPassword}
            onChange={(event) => setCurrentPassword(event.target.value)}
            autoComplete="current-password"
          />
        </Field>
        <Field
          label={t("auth.changePassword.newPassword", { defaultValue: "New password" })}
          hint={t("auth.changePassword.passwordHint", { defaultValue: PASSWORD_HINT })}
          required
        >
          <PasswordInput
            value={newPassword}
            onChange={(event) => setNewPassword(event.target.value)}
            autoComplete="new-password"
            minLength={PASSWORD_MIN_LENGTH}
            maxLength={PASSWORD_MAX_LENGTH}
            pattern={PASSWORD_PATTERN}
          />
        </Field>
        <Field
          label={t("auth.changePassword.confirmPassword", {
            defaultValue: "Confirm new password",
          })}
          hint={confirmPasswordMessage}
          required
        >
          <PasswordInput
            ref={confirmPasswordRef}
            value={confirmPassword}
            onChange={(event) => setConfirmPassword(event.target.value)}
            autoComplete="new-password"
          />
        </Field>
        {errorMessage ? <Alert tone="danger">{errorMessage}</Alert> : null}
        <Button type="submit" variant="ink" fullWidth pending={isBusy}>
          {t("auth.changePassword.submit", { defaultValue: "Update password" })}
        </Button>
      </form>
      <Button variant="ghost" fullWidth render={<Link to={backTo} />}>
        {t("auth.changePassword.backToSettings", { defaultValue: "Back to settings" })}
      </Button>
    </EntryShell>
  );
}
