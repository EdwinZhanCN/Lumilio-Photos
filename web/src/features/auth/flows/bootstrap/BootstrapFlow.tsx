import React from "react";
import { Alert, Button, Field, Input, PasswordInput, SegmentedControl } from "@lumilio/ui";
import { useI18n, type SupportedLanguage } from "@/lib/i18n.tsx";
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
import PrimarySetupPanel from "../primary-setup/PrimarySetupPanel.tsx";
import { useBootstrapFlow } from "./useBootstrapFlow.ts";

const LANGUAGE_OPTIONS = [
  { value: "en", label: "English" },
  { value: "zh", label: "中文" },
];

/**
 * First-run setup. Four numbered steps, each a centred column: the account,
 * where photographs are kept, optional two-factor security, and the first
 * photographs arriving on the Assets wall.
 */
const BootstrapFlow: React.FC = () => {
  const { t } = useI18n();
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
    current,
    total,
    completeStorage,
    language,
    setLanguage,
    region,
    setRegion,
    openLibrary,
  } = useBootstrapFlow();

  const errorText = displayError ? t(displayError, { defaultValue: displayError }) : null;
  const stepProps = { current, total };

  if (current === 4) {
    return (
      <EntryShell
        wide
        step={stepProps}
        title={t("auth.bootstrap.photos.title", { defaultValue: "Add your first photographs" })}
      >
        <p className="text-body text-fg-muted">
          {t("auth.bootstrap.photos.body", {
            defaultValue:
              "Your Primary Repository is ready. Photographs you add appear on the Assets wall as soon as the Server knows them.",
          })}
        </p>
        <Button variant="ink" size="lg" fullWidth onClick={openLibrary}>
          {t("auth.bootstrap.photos.open", { defaultValue: "Open Lumilio Photos" })}
        </Button>
      </EntryShell>
    );
  }

  if (current === 3) {
    if (step === "passkey") {
      return (
        <EntryShell
          wide
          step={stepProps}
          title={t("auth.bootstrap.passkey.title", { defaultValue: "Add an admin passkey" })}
          description={t("auth.bootstrap.passkey.subtitle", {
            defaultValue: "Optional. A fast, phishing-resistant way to sign in as admin.",
          })}
        >
          <PasskeySetup
            size="lg"
            code={passkeySecurityCode}
            onCodeChange={setPasskeySecurityCode}
            onCreate={() => void handleCreatePasskey()}
            busy={isBusy}
            error={errorText}
            actionLabel={t("auth.bootstrap.passkey.action", {
              defaultValue: "Create admin passkey",
            })}
            secondary={{
              label: t("auth.bootstrap.passkey.skip", { defaultValue: "Skip for now" }),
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
          wide
          step={stepProps}
          title={t("auth.bootstrap.recovery.title", { defaultValue: "Save admin recovery codes" })}
          description={t("auth.bootstrap.recovery.subtitle", {
            defaultValue: "The only way to recover the server if every factor is lost.",
          })}
        >
          <RecoveryCodes
            size="lg"
            codes={recoveryCodes}
            confirmLabel={t("auth.bootstrap.recovery.cta", { defaultValue: "Continue" })}
            onConfirm={handleFinish}
          />
        </EntryShell>
      );
    }
    return (
      <EntryShell
        wide
        step={stepProps}
        title={t("auth.bootstrap.totp.title", { defaultValue: "Add an authenticator app" })}
        description={t("auth.bootstrap.totp.subtitle", {
          defaultValue: "Optional. Scan and verify to enable an authenticator app.",
        })}
      >
        <TotpSetup
          size="lg"
          otpauthUri={totpSetup?.otpauth_uri ?? ""}
          secret={totpSetup?.secret ?? ""}
          code={totpCode}
          onCodeChange={setTotpCode}
          onVerify={() => void handleCompleteTotp()}
          busy={isBusy}
          error={errorText}
          verifyLabel={t("auth.register.verifyAndEnable", { defaultValue: "Verify & enable" })}
          secondary={{
            label: t("auth.bootstrap.totp.skip", { defaultValue: "Skip for now" }),
            onClick: handleSkipTotp,
            disabled: isBusy,
          }}
        />
      </EntryShell>
    );
  }

  if (current === 2) {
    return (
      <EntryShell
        wide
        step={stepProps}
        title={t("auth.bootstrap.repository.title", { defaultValue: "Create Primary Repository" })}
        description={t("auth.bootstrap.repository.subtitle", {
          defaultValue:
            "The Primary Repository is the first concrete media unit inside the configured Default Storage Location.",
        })}
      >
        <PrimarySetupPanel variant="bootstrap" onCompleted={completeStorage} />
      </EntryShell>
    );
  }

  return (
    <EntryShell
      wide
      step={stepProps}
      title={t("auth.bootstrap.admin.title", { defaultValue: "Create the administrator" })}
      description={t("auth.bootstrap.admin.subtitle", {
        defaultValue: "This account can manage the server, Repositories, and members.",
      })}
    >
      <form className="flex flex-col gap-4" onSubmit={handleStartRegistration}>
        <Field
          label={t("auth.register.username", { defaultValue: "Admin username" })}
          hint={t("auth.register.usernameHint", { defaultValue: USERNAME_HINT })}
        >
          <Input
            size="lg"
            type="text"
            placeholder={t("auth.register.usernamePlaceholder", { defaultValue: "admin" })}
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
              size="lg"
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
            size="lg"
            value={confirmPassword}
            onChange={(event) => setConfirmPassword(event.target.value)}
            placeholder={t("auth.register.confirmPasswordPlaceholder", {
              defaultValue: "Re-enter password",
            })}
            autoComplete="new-password"
            ref={confirmPasswordRef}
          />
        </Field>
        <div className="flex flex-col gap-4">
          <Field label={t("settings.language", { defaultValue: "Language" })}>
            <SegmentedControl
              aria-label={t("settings.language", { defaultValue: "Language" })}
              value={language}
              onValueChange={(value) => setLanguage(value as SupportedLanguage)}
              options={LANGUAGE_OPTIONS}
            />
          </Field>
          <Field label={t("settings.region", { defaultValue: "Region" })}>
            <SegmentedControl
              aria-label={t("settings.region", { defaultValue: "Region" })}
              value={region}
              onValueChange={(value) => setRegion(value as "china" | "other")}
              options={[
                {
                  value: "china",
                  label: t("settings.regionOptions.china", { defaultValue: "China" }),
                },
                {
                  value: "other",
                  label: t("settings.regionOptions.other", { defaultValue: "Other" }),
                },
              ]}
            />
          </Field>
        </div>
        {errorText ? <Alert tone="danger">{errorText}</Alert> : null}
        <Button type="submit" variant="ink" size="lg" fullWidth pending={isBusy}>
          {t("auth.bootstrap.admin.submit", { defaultValue: "Create admin & continue" })}
        </Button>
      </form>
    </EntryShell>
  );
};

export default BootstrapFlow;
