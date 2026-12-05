import React from "react";
import { Link } from "react-router-dom";
import { Alert, Button, Field, Input, PasswordInput, SegmentedControl, Spinner } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";
import { EntryShell } from "../../components/EntryShell.tsx";
import { RecoveryCodes } from "../../components/RecoveryCodes.tsx";
import { TotpSetup } from "../../components/TotpSetup.tsx";
import { useMFAFlow } from "./useMFAFlow.ts";

export default function MFAFlow(): React.ReactNode {
  const { t } = useI18n();
  const {
    statusQuery,
    status,
    setupResponse,
    verificationCode,
    setVerificationCode,
    password,
    setPassword,
    securityCode,
    setSecurityCode,
    securityMethod,
    setSecurityMethod,
    error,
    recoveryCodes,
    activeAction,
    setActiveAction,
    backTo,
    resetAction,
    handleBeginSetup,
    handleEnable,
    handleDisable,
    handleRegenerate,
    finishRecoveryCodes,
    isBeginningSetup,
    isEnabling,
    isDisabling,
    isRegenerating,
  } = useMFAFlow();

  const cancel = t("common.cancel", { defaultValue: "Cancel" });
  const backToSettings = t("auth.mfa.backToSettings", { defaultValue: "Back to settings" });
  const errorAlert = error ? <Alert tone="danger">{error}</Alert> : null;

  const backLink = (label: string) => (
    <Button variant="ghost" fullWidth render={<Link to={backTo} />}>
      {label}
    </Button>
  );

  const currentPassword = (
    <Field label={t("settings.account.mfa.currentPassword", { defaultValue: "Current password" })}>
      <PasswordInput
        value={password}
        onChange={(event) => setPassword(event.target.value)}
        autoComplete="current-password"
      />
    </Field>
  );

  const existingFactor = (
    <>
      <Field label={t("auth.mfa.existingFactor", { defaultValue: "Existing factor" })}>
        <SegmentedControl
          aria-label={t("auth.mfa.existingFactor", { defaultValue: "Existing factor" })}
          value={securityMethod}
          onValueChange={(value) => setSecurityMethod(value as "totp" | "recovery_code")}
          options={[
            {
              value: "totp",
              label: t("auth.mfa.totpCode", { defaultValue: "Authenticator code" }),
            },
            {
              value: "recovery_code",
              label: t("auth.mfa.recoveryCode", { defaultValue: "Recovery code" }),
            },
          ]}
        />
      </Field>
      <Field
        label={t("auth.mfa.existingFactorCode", {
          defaultValue: "Current authenticator or recovery code",
        })}
        required
      >
        <Input
          value={securityCode}
          onChange={(event) => setSecurityCode(event.target.value)}
          inputMode={securityMethod === "totp" ? "numeric" : undefined}
          autoComplete="one-time-code"
        />
      </Field>
    </>
  );

  let title: string;
  let description: string | undefined;
  let body: React.ReactNode;

  if (statusQuery.isLoading) {
    title = t("auth.mfa.introTitle", { defaultValue: "Two-factor authentication" });
    body = (
      <p className="flex items-center gap-2 text-body text-fg-muted">
        <Spinner size={16} label={t("common.loading", { defaultValue: "Loading..." })} />
        {t("common.loading", { defaultValue: "Loading..." })}
      </p>
    );
  } else if (recoveryCodes.length > 0) {
    title = t("settings.account.mfa.recoveryCodesTitle", {
      defaultValue: "Save your recovery codes",
    });
    description = t("auth.mfa.recoverySubtitle", {
      defaultValue: "Your last resort if you lose your authenticator.",
    });
    body = (
      <RecoveryCodes
        codes={recoveryCodes}
        confirmLabel={t("common.done", { defaultValue: "Done" })}
        checkboxLabel={t("auth.register.recoverySavedConfirm", {
          defaultValue: "I’ve saved my recovery codes somewhere safe",
        })}
        onConfirm={finishRecoveryCodes}
      />
    );
  } else if (activeAction === "setup") {
    title = t("auth.mfa.confirmSetup", { defaultValue: "Confirm account security" });
    description = t("auth.mfa.confirmSetupSubtitle", {
      defaultValue: "Enter your current password before creating an authenticator secret.",
    });
    body = (
      <form
        className="flex flex-col gap-4"
        onSubmit={(event) => {
          event.preventDefault();
          void handleBeginSetup();
        }}
      >
        {currentPassword}
        {status?.totp_enabled ? existingFactor : null}
        {errorAlert}
        <Button type="submit" variant="ink" fullWidth pending={isBeginningSetup}>
          {t("auth.mfa.continueSetup", { defaultValue: "Continue" })}
        </Button>
        <Button type="button" variant="ghost" fullWidth onClick={resetAction}>
          {cancel}
        </Button>
      </form>
    );
  } else if (setupResponse) {
    title = t("auth.mfa.setupTitle", { defaultValue: "Add your authenticator" });
    description = t("auth.mfa.setupSubtitle", {
      defaultValue: "Scan the code with your authenticator app.",
    });
    body = (
      <>
        <TotpSetup
          otpauthUri={setupResponse.otpauth_uri ?? ""}
          secret={setupResponse.secret ?? ""}
          code={verificationCode}
          onCodeChange={setVerificationCode}
          onVerify={() => void handleEnable()}
          busy={isEnabling}
          error={error}
          verifyLabel={t("settings.account.mfa.enableButton", { defaultValue: "Verify & enable" })}
        />
        {backLink(cancel)}
      </>
    );
  } else if (activeAction === "disable") {
    title = t("settings.account.mfa.confirmDisable", { defaultValue: "Disable two-factor" });
    description = t("auth.mfa.disableSubtitle", {
      defaultValue:
        "This turns off all MFA. Any passkeys on your account will be removed too. Confirm with your password.",
    });
    body = (
      <form className="flex flex-col gap-4" onSubmit={handleDisable}>
        {currentPassword}
        {existingFactor}
        {errorAlert}
        <Button type="submit" variant="danger" fullWidth pending={isDisabling}>
          {t("settings.account.mfa.confirmDisable", { defaultValue: "Disable two-factor" })}
        </Button>
        <Button type="button" variant="ghost" fullWidth onClick={resetAction}>
          {cancel}
        </Button>
      </form>
    );
  } else if (activeAction === "regenerate") {
    title = t("settings.account.mfa.regenerateTitle", {
      defaultValue: "Regenerate recovery codes",
    });
    description = t("auth.mfa.regenerateSubtitle", {
      defaultValue: "This invalidates your existing codes.",
    });
    body = (
      <form className="flex flex-col gap-4" onSubmit={handleRegenerate}>
        {currentPassword}
        {existingFactor}
        {errorAlert}
        <Button type="submit" variant="ink" fullWidth pending={isRegenerating}>
          {t("settings.account.mfa.confirmRegenerate", { defaultValue: "Generate new codes" })}
        </Button>
        <Button type="button" variant="ghost" fullWidth onClick={resetAction}>
          {cancel}
        </Button>
      </form>
    );
  } else if (status?.totp_enabled) {
    title = t("auth.mfa.enabledTitle", { defaultValue: "Two-factor is on" });
    description = t("settings.account.mfa.remainingCodes", {
      defaultValue: "{{count}} recovery codes remaining",
      count: status?.recovery_codes_remaining ?? 0,
    });
    body = (
      <div className="flex flex-col gap-3">
        {errorAlert}
        <Button variant="ink" fullWidth onClick={() => setActiveAction("regenerate")}>
          {t("settings.account.mfa.regenerateButton", {
            defaultValue: "Regenerate recovery codes",
          })}
        </Button>
        <Button variant="ghost" fullWidth onClick={() => setActiveAction("disable")}>
          {t("settings.account.mfa.disableButton", { defaultValue: "Disable two-factor" })}
        </Button>
        {backLink(backToSettings)}
      </div>
    );
  } else {
    title = t("auth.mfa.introTitle", { defaultValue: "Two-factor authentication" });
    description = t("auth.mfa.introSubtitle", {
      defaultValue: "Protect your account with a TOTP authenticator app.",
    });
    body = (
      <div className="flex flex-col gap-3">
        {errorAlert}
        <Button
          variant="ink"
          fullWidth
          pending={isBeginningSetup}
          onClick={() => setActiveAction("setup")}
        >
          {t("settings.account.mfa.beginSetup", { defaultValue: "Set up two-factor" })}
        </Button>
        {backLink(backToSettings)}
      </div>
    );
  }

  return (
    <EntryShell title={title} description={description}>
      {body}
    </EntryShell>
  );
}
