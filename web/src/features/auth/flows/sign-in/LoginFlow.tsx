import React from "react";
import { Link } from "react-router-dom";
import { ArrowLeft, Fingerprint } from "lucide-react";
import { Alert, Button, Field, Input, PasswordInput } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";
import {
  USERNAME_HINT,
  USERNAME_MAX_LENGTH,
  USERNAME_MIN_LENGTH,
  USERNAME_PATTERN,
  normalizeUsernameInput,
} from "../../model/credentialPolicy.ts";
import { BrowserSecurityNotice } from "../../components/BrowserSecurityNotice.tsx";
import { EntryShell } from "../../components/EntryShell.tsx";
import { OneTimeCodeInput } from "../../components/OneTimeCodeInput.tsx";
import { useLoginFlow } from "./useLoginFlow.ts";

const LoginFlow: React.FC = () => {
  const { t } = useI18n();
  const {
    step,
    challenge,
    username,
    setUsername,
    password,
    setPassword,
    mfaCode,
    setMfaCode,
    mfaMethod,
    displayName,
    recoveryCodeAvailable,
    passkeyBusy,
    identifyBusy,
    displayError,
    usernameValid,
    isLoading,
    passkeyUnsupportedNote,
    passwordInputRef,
    registrationState,
    goToIdentify,
    goToPassword,
    handleIdentify,
    handlePasswordLogin,
    handlePasskeyLogin,
    handleVerifyMFA,
    handleBackFromMFA,
    toggleMFAMethod,
  } = useLoginFlow();

  const title = t("auth.login.title", { defaultValue: "Sign in to Lumilio Photos" });
  const errorAlert = displayError ? (
    <Alert tone="danger">{t(displayError, { defaultValue: displayError })}</Alert>
  ) : null;
  const backToUsername = (
    <Button variant="ghost" fullWidth leadingIcon={<ArrowLeft />} onClick={goToIdentify}>
      {t("auth.login.backToUsername", { defaultValue: "Use a different username" })}
    </Button>
  );

  /* ----------------------------------------------------- MFA verify view --- */
  if (step === "mfa" && challenge) {
    const isRecovery = mfaMethod === "recovery_code";
    return (
      <EntryShell
        title={
          isRecovery
            ? t("auth.login.recoveryTitle", { defaultValue: "Enter a recovery code" })
            : t("auth.login.verifyTitle", { defaultValue: "Two-factor authentication" })
        }
        description={
          isRecovery
            ? t("auth.login.recoveryHint", {
                defaultValue: "Use one of the codes you saved when setting up your account.",
              })
            : t("auth.login.verifyPrompt", {
                defaultValue: "Enter the 6-digit code from your authenticator app for {{name}}.",
                name: displayName,
              })
        }
      >
        <BrowserSecurityNotice />
        <form
          className="flex flex-col gap-4"
          onSubmit={(event) => {
            event.preventDefault();
            void handleVerifyMFA();
          }}
        >
          {isRecovery ? (
            <Field label={t("auth.login.recoveryCode", { defaultValue: "Recovery code" })}>
              <Input
                placeholder="xxxxx-xxxxx"
                value={mfaCode}
                onChange={(event) => setMfaCode(event.target.value)}
                autoComplete="one-time-code"
                autoFocus
              />
            </Field>
          ) : (
            <Field label={t("auth.mfa.totpCode", { defaultValue: "Authenticator code" })}>
              <OneTimeCodeInput
                value={mfaCode}
                onValueChange={setMfaCode}
                onComplete={(value) => void handleVerifyMFA(value)}
                autoFocus
              />
            </Field>
          )}
          {errorAlert}
          <Button
            type="submit"
            variant="ink"
            fullWidth
            pending={isLoading}
            disabled={isRecovery ? mfaCode.trim().length < 8 : mfaCode.length < 6}
          >
            {isRecovery
              ? t("auth.login.useRecoveryCode", { defaultValue: "Use recovery code" })
              : t("auth.login.verifyButton", { defaultValue: "Verify" })}
          </Button>
        </form>
        <div className="flex flex-col gap-1">
          {recoveryCodeAvailable ? (
            <Button variant="ghost" fullWidth onClick={toggleMFAMethod}>
              {isRecovery
                ? t("auth.login.useAuthenticatorCode", {
                    defaultValue: "Use an authenticator code instead",
                  })
                : t("auth.login.useRecoveryCodeInstead", {
                    defaultValue: "Can’t access your app? Use a recovery code",
                  })}
            </Button>
          ) : null}
          <Button variant="ghost" fullWidth leadingIcon={<ArrowLeft />} onClick={handleBackFromMFA}>
            {t("auth.login.backToSignIn", { defaultValue: "Back to sign in" })}
          </Button>
        </div>
      </EntryShell>
    );
  }

  /* ------------------------------------------------------ identify step --- */
  if (step === "identify") {
    return (
      <EntryShell
        title={title}
        description={t("auth.login.identifySubtitle", {
          defaultValue: "Enter your username to continue.",
        })}
      >
        <BrowserSecurityNotice />
        <form className="flex flex-col gap-4" onSubmit={(event) => void handleIdentify(event)}>
          <Field
            label={t("auth.login.username", { defaultValue: "Username" })}
            hint={t("auth.login.usernameHint", { defaultValue: USERNAME_HINT })}
          >
            <Input
              type="text"
              placeholder={t("auth.login.usernamePlaceholder", { defaultValue: "your-username" })}
              value={username}
              onChange={(event) => setUsername(normalizeUsernameInput(event.target.value))}
              pattern={USERNAME_PATTERN}
              minLength={USERNAME_MIN_LENGTH}
              maxLength={USERNAME_MAX_LENGTH}
              autoComplete="username webauthn"
              autoFocus
            />
          </Field>
          {errorAlert}
          <Button
            type="submit"
            variant="ink"
            fullWidth
            pending={identifyBusy}
            disabled={!usernameValid}
          >
            {t("auth.login.continue", { defaultValue: "Continue" })}
          </Button>
        </form>
        <p className="text-body text-fg-muted">
          {t("auth.login.registerPrompt", { defaultValue: "New to Lumilio Photos?" })}{" "}
          <Link
            to="/register"
            state={registrationState}
            className="text-accent-text underline-offset-2 hover:underline"
          >
            {t("auth.login.register", { defaultValue: "Create an account" })}
          </Link>
        </p>
      </EntryShell>
    );
  }

  /* -------------------------------------------------------- passkey step --- */
  if (step === "passkey") {
    return (
      <EntryShell
        title={title}
        description={t("auth.login.passkeySubtitle", {
          defaultValue: "Continue as {{username}} with a passkey.",
          username,
        })}
      >
        <BrowserSecurityNotice />
        {errorAlert}
        <Button
          variant="outline"
          fullWidth
          leadingIcon={<Fingerprint />}
          pending={passkeyBusy}
          onClick={() => void handlePasskeyLogin()}
        >
          {t("auth.login.passkeySubmit", { defaultValue: "Sign in with a passkey" })}
        </Button>
        <div className="flex flex-col gap-1">
          <Button variant="ghost" fullWidth onClick={() => goToPassword(null)}>
            {t("auth.login.usePasswordInstead", { defaultValue: "Use password instead" })}
          </Button>
          {backToUsername}
        </div>
      </EntryShell>
    );
  }

  /* ------------------------------------------------------- password step --- */
  return (
    <EntryShell
      title={title}
      description={t("auth.login.passwordSubtitle", {
        defaultValue: "Enter the password for {{username}}.",
        username,
      })}
    >
      <BrowserSecurityNotice />
      {passkeyUnsupportedNote ? <Alert tone="neutral">{passkeyUnsupportedNote}</Alert> : null}
      <form className="flex flex-col gap-4" onSubmit={(event) => void handlePasswordLogin(event)}>
        <Field label={t("auth.login.password", { defaultValue: "Password" })}>
          <PasswordInput
            value={password}
            onChange={(event) => setPassword(event.target.value)}
            autoComplete="current-password"
            ref={passwordInputRef}
          />
        </Field>
        {errorAlert}
        <Button
          type="submit"
          variant="ink"
          fullWidth
          pending={isLoading}
          disabled={password.length === 0}
        >
          {t("auth.login.signIn", { defaultValue: "Sign in" })}
        </Button>
      </form>
      {backToUsername}
    </EntryShell>
  );
};

export default LoginFlow;
