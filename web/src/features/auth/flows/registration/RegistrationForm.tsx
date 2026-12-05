import React from "react";
import { Link, useLocation } from "react-router-dom";
import { Alert, Button, Field, Input, PasswordInput } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";
import { useRegistrationFlow } from "./useRegistrationFlow.ts";
import {
  PASSWORD_HINT,
  USERNAME_HINT,
  USERNAME_MAX_LENGTH,
  USERNAME_MIN_LENGTH,
  USERNAME_PATTERN,
  normalizeUsernameInput,
} from "../../model/credentialPolicy.ts";
import { EntryShell } from "../../components/EntryShell.tsx";
import { PasskeySetup } from "../../components/PasskeySetup.tsx";
import { PasswordStrength } from "../../components/PasswordStrength.tsx";
import { RecoveryCodes } from "../../components/RecoveryCodes.tsx";
import { TotpSetup } from "../../components/TotpSetup.tsx";

type RegistrationFormProps = {
  credentialTitle: string;
  credentialSubtitle: string;
  credentialSubmitLabel: string;
  credentialPrompt?: {
    title: string;
    body: string;
  };
  showLoginLink?: boolean;
};

const RegistrationForm: React.FC<RegistrationFormProps> = ({
  credentialTitle,
  credentialSubtitle,
  credentialSubmitLabel,
  credentialPrompt,
  showLoginLink = true,
}) => {
  const { t } = useI18n();
  const location = useLocation();
  const {
    step,
    username,
    setUsername,
    password,
    setPassword,
    confirmPassword,
    setConfirmPassword,
    confirmPasswordRef,
    totpSetup,
    totpCode,
    setTotpCode,
    passkeySecurityCode,
    setPasskeySecurityCode,
    recoveryCodes,
    displayError,
    isBusy,
    handleStartRegistration,
    handleCreatePasskey,
    handleSkipPasskey,
    handleCompleteTotp,
    handleSkipTotp,
    handleFinish,
  } = useRegistrationFlow();

  const errorText = displayError ? t(displayError, { defaultValue: displayError }) : null;
  const skip = t("auth.register.skipTotp", { defaultValue: "Skip for now" });

  if (step === "totp" && totpSetup) {
    return (
      <EntryShell
        title={t("auth.register.totpTitle", { defaultValue: "Add your authenticator" })}
        description={t("auth.register.totpSubtitle", {
          defaultValue: "Optional. Scan the code with your authenticator app.",
        })}
      >
        <TotpSetup
          otpauthUri={totpSetup.otpauth_uri ?? ""}
          secret={totpSetup.secret ?? ""}
          code={totpCode}
          onCodeChange={setTotpCode}
          onVerify={() => void handleCompleteTotp()}
          busy={isBusy}
          error={errorText}
          verifyLabel={t("auth.register.verifyAndEnable", { defaultValue: "Verify & enable" })}
          secondary={{ label: skip, onClick: handleSkipTotp, disabled: isBusy }}
        />
      </EntryShell>
    );
  }

  if (step === "passkey") {
    return (
      <EntryShell
        title={t("auth.register.passkeyStepTitle", { defaultValue: "Add a passkey" })}
        description={t("auth.register.passkeyStepSubtitle", {
          defaultValue: "Optional. The fastest, safest way to sign in next time.",
        })}
      >
        <PasskeySetup
          code={passkeySecurityCode}
          onCodeChange={setPasskeySecurityCode}
          onCreate={() => void handleCreatePasskey()}
          busy={isBusy}
          error={errorText}
          actionLabel={t("auth.register.passkeyAction", { defaultValue: "Create a passkey" })}
          secondary={{
            label: t("auth.register.skipPasskey", { defaultValue: "Skip for now" }),
            onClick: handleSkipPasskey,
            disabled: isBusy,
          }}
        />
      </EntryShell>
    );
  }

  if (step === "recovery") {
    return (
      <EntryShell
        title={t("auth.register.recoveryTitle", { defaultValue: "Save your recovery codes" })}
        description={t("auth.register.recoverySubtitle", {
          defaultValue: "Your last resort if you lose every other factor.",
        })}
      >
        <RecoveryCodes
          codes={recoveryCodes}
          confirmLabel={t("auth.register.finish", { defaultValue: "Continue to Lumilio Photos" })}
          checkboxLabel={t("auth.register.recoverySavedConfirm", {
            defaultValue: "I’ve saved my recovery codes somewhere safe",
          })}
          onConfirm={handleFinish}
        />
      </EntryShell>
    );
  }

  return (
    <EntryShell title={credentialTitle} description={credentialSubtitle}>
      <form className="flex flex-col gap-4" onSubmit={handleStartRegistration}>
        <Field
          label={t("auth.register.username", { defaultValue: "Username" })}
          hint={t("auth.register.usernameHint", { defaultValue: USERNAME_HINT })}
        >
          <Input
            type="text"
            placeholder={t("auth.register.usernamePlaceholder", { defaultValue: "your-username" })}
            value={username}
            onChange={(event) => setUsername(normalizeUsernameInput(event.target.value))}
            pattern={USERNAME_PATTERN}
            minLength={USERNAME_MIN_LENGTH}
            maxLength={USERNAME_MAX_LENGTH}
            autoComplete="username"
            required
          />
        </Field>
        <div className="flex flex-col gap-2">
          <Field
            label={t("auth.register.password", { defaultValue: "Password" })}
            hint={t("auth.register.passwordHint", { defaultValue: PASSWORD_HINT })}
          >
            <PasswordInput
              value={password}
              onChange={(event) => setPassword(event.target.value)}
              autoComplete="new-password"
            />
          </Field>
          <PasswordStrength value={password} />
        </div>
        <Field
          label={t("auth.register.confirmPassword", { defaultValue: "Confirm password" })}
          hint={t("auth.register.confirmPasswordHint", {
            defaultValue: "Passwords must match exactly.",
          })}
        >
          <PasswordInput
            value={confirmPassword}
            onChange={(event) => setConfirmPassword(event.target.value)}
            placeholder={t("auth.register.confirmPasswordPlaceholder", {
              defaultValue: "Re-enter password",
            })}
            autoComplete="new-password"
            ref={confirmPasswordRef}
          />
        </Field>
        {credentialPrompt ? (
          <Alert tone="neutral" title={credentialPrompt.title}>
            {credentialPrompt.body}
          </Alert>
        ) : (
          <p className="text-caption text-fg-muted">
            {t("auth.register.mfaOptionalNotice", {
              defaultValue:
                "You can add two-factor authentication next. It’s optional, and you can do it later in settings.",
            })}
          </p>
        )}
        {errorText ? <Alert tone="danger">{errorText}</Alert> : null}
        <Button type="submit" variant="ink" fullWidth pending={isBusy}>
          {credentialSubmitLabel}
        </Button>
      </form>
      {showLoginLink ? (
        <p className="text-body text-fg-muted">
          {t("auth.register.haveAccount", { defaultValue: "Already have an account?" })}{" "}
          <Link
            to="/login"
            state={location.state}
            className="text-accent-text underline-offset-2 hover:underline"
          >
            {t("auth.register.login", { defaultValue: "Sign in" })}
          </Link>
        </p>
      ) : null}
    </EntryShell>
  );
};

export default RegistrationForm;
