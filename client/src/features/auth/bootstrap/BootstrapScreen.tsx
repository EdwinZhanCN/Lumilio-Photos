// First-run setup (web/src/features/auth/flows/bootstrap on nsh). Four
// numbered steps, each a wide EntryShell with 40 px controls: the account,
// where photographs are kept, optional two-factor security, and the first
// photographs. Loaded with import(): it uses the controls part, which a
// normal sign-in does not need (P8).
import { signal, Text, View } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { t } from "nsh/i18n";
import { Alert, Button, Field, PasswordInput } from "lumilio-ui";
import { SegmentedControl } from "lumilio-ui/controls";
import { localizeAPIProblem } from "../../../lib/problem";
import { effectiveLanguage, region, setLanguagePreference, setRegionPreference, type Language } from "../../../lib/preferences";
import { PrimarySetupPanel } from "../primary/PrimarySetupPanel";
import { EntryShell } from "../EntryShell";
import { passwordProblem, usernameProblem } from "../policy";
import { PasskeySetup, PasswordStrength, RecoveryCodes, TotpSetup } from "../RegistrationFields";
import { beginTotp, createAdminPasskey, enableTotp, passkeySupported, registerAdmin, UsernameTaken, type TotpSetup as TotpSetupData } from "./flow";

type Step = "credentials" | "storage" | "totp" | "passkey" | "recovery" | "photos";
const numberOf: Record<Step, number> = { credentials: 1, storage: 2, totp: 3, passkey: 3, recovery: 3, photos: 4 };
const TOTAL = 4;

/** web/'s Field around a control that names itself: the visible label above it. */
function Labelled(props: { label: string; children?: JSX.Element }) {
  return (
    <View class="gap-1.5">
      <Text accessibilityElementsHidden class="text-xs font-medium text-fg-muted">
        {props.label}
      </Text>
      {props.children}
    </View>
  );
}

export function BootstrapScreen(props: { onFinished: () => void }) {
  const step = signal<Step>("credentials");
  const username = signal("");
  const password = signal("");
  const confirm = signal("");
  const mismatch = signal(false);
  // What the Server would refuse is said from the first try to submit on, until it is put right.
  const checked = signal(false);
  const usernameError = () => (checked() && usernameProblem(username())) || undefined;
  const passwordError = () => (checked() && passwordProblem(password())) || undefined;
  const error = signal("");
  const busy = signal(false);
  const totp = signal<TotpSetupData | null>(null);
  const code = signal("");
  const passkeyCode = signal("");
  const codes = signal<string[]>([]);
  let registered = false;
  let passkeys = false;
  const stepOf = (current: Step) => ({ current: numberOf[current], total: TOTAL });

  async function run(action: () => Promise<void>, fallback: string, onFailure?: () => void) {
    if (busy()) return;
    busy.set(true);
    error.set("");
    try {
      await action();
    } catch (failure) {
      error.set(failure instanceof UsernameTaken ? t("auth.policy.usernameTaken") : localizeAPIProblem(failure, fallback));
      onFailure?.();
    } finally {
      busy.set(false);
    }
  }

  const submitAccount = () => {
    if (!username() || !password()) return;
    // web/ checks the match on submit (the confirm field's validity).
    mismatch.set(password() !== confirm());
    checked.set(true);
    error.set("");
    if (mismatch() || usernameError() || passwordError()) return;
    void run(async () => {
      // The account exists once registered: a retry restarts only TOTP setup.
      if (!registered) {
        await registerAdmin(username(), password());
        registered = true;
      }
      totp.set(await beginTotp(password()));
      code.set("");
      passkeys = await passkeySupported().catch(() => false);
      step.set("storage");
    }, t("auth.register.startError"));
  };

  const submitTotp = () =>
    void run(
      async () => {
        codes.set(await enableTotp(totp()!, code()));
        // Enabling TOTP spends this code; the passkey asks for a fresh one.
        passkeyCode.set("");
        step.set(passkeys ? "passkey" : "recovery");
      },
      t("auth.register.totpSetupCompleteError"),
      () => code.set(""),
    );

  const submitPasskey = () =>
    void run(async () => {
      await createAdminPasskey(password(), passkeyCode());
      step.set("recovery");
    }, t("auth.register.passkeyVerifyError"));

  return (
    <View class="min-h-0 flex-1">
      <If when={step() === "credentials"}>
        <EntryShell wide step={stepOf("credentials")} title={t("auth.bootstrap.admin.title")} description={t("auth.bootstrap.admin.subtitle")}>
          <View class="gap-4">
            <Field
              size="lg"
              label={t("auth.register.username")}
              placeholder={t("auth.register.usernamePlaceholder")}
              hint={t("auth.register.usernameHint")}
              error={usernameError()}
              maxLength={32}
              value={username()}
              autoComplete="username"
              autoFocus
              onChange={(v) => username.set(v.trim().toLowerCase())}
            />
            <View class="gap-2">
              <PasswordInput
                size="lg"
                label={t("auth.register.password")}
                hint={t("auth.register.passwordHint")}
                error={passwordError()}
                showPasswordLabel={t("ui.showPassword")}
                hidePasswordLabel={t("ui.hidePassword")}
                maxLength={72}
                value={password()}
                autoComplete="new-password"
                onChange={(v) => password.set(v)}
              />
              <PasswordStrength value={password()} />
            </View>
            <PasswordInput
              size="lg"
              label={t("auth.register.confirmPassword")}
              placeholder={t("auth.register.confirmPasswordPlaceholder")}
              hint={mismatch() ? undefined : t("auth.register.confirmPasswordHint")}
              error={mismatch() ? t("auth.register.confirmPasswordHint") : undefined}
              showPasswordLabel={t("ui.showPassword")}
              hidePasswordLabel={t("ui.hidePassword")}
              maxLength={72}
              value={confirm()}
              autoComplete="new-password"
              onChange={(v) => {
                mismatch.set(false);
                confirm.set(v);
              }}
              onSubmit={submitAccount}
            />
            <View class="gap-4">
              <Labelled label={t("settings.language")}>
                <SegmentedControl
                  label={t("settings.language")}
                  value={effectiveLanguage()}
                  options={[
                    { value: "en", title: "English" },
                    { value: "zh", title: "中文" },
                  ]}
                  onChange={(v) => void setLanguagePreference(v as Language)}
                />
              </Labelled>
              <Labelled label={t("settings.region")}>
                <SegmentedControl
                  label={t("settings.region")}
                  value={region()}
                  options={[
                    { value: "china", title: t("settings.regionOptions.china") },
                    { value: "other", title: t("settings.regionOptions.other") },
                  ]}
                  onChange={(v) => void setRegionPreference(v === "china" ? "china" : "other")}
                />
              </Labelled>
            </View>
            <If when={error()}>
              <Alert tone="danger">{error()}</Alert>
            </If>
            <Button variant="primary" size="lg" fullWidth label={t("auth.bootstrap.admin.submit")} pending={busy()} disabled={!username() || !password()} onPress={submitAccount} />
          </View>
        </EntryShell>
      </If>
      <If when={step() === "storage"}>
        <EntryShell wide step={stepOf("storage")} title={t("auth.bootstrap.repository.title")} description={t("auth.bootstrap.repository.subtitle")}>
          <PrimarySetupPanel variant="bootstrap" onCompleted={() => step.set("totp")} />
        </EntryShell>
      </If>
      <If when={step() === "totp"}>
        <EntryShell wide step={stepOf("totp")} title={t("auth.bootstrap.totp.title")} description={t("auth.bootstrap.totp.subtitle")}>
          <TotpSetup
            size="lg"
            otpauthUri={totp()?.otpauth_uri ?? ""}
            secret={totp()?.secret ?? ""}
            code={code()}
            onCodeChange={(value) => code.set(value)}
            onVerify={submitTotp}
            busy={busy()}
            error={error() || undefined}
            verifyLabel={t("auth.register.verifyAndEnable")}
            secondary={{ label: t("auth.bootstrap.totp.skip"), onPress: () => step.set("photos"), disabled: busy() }}
          />
        </EntryShell>
      </If>
      <If when={step() === "passkey"}>
        <EntryShell wide step={stepOf("passkey")} title={t("auth.bootstrap.passkey.title")} description={t("auth.bootstrap.passkey.subtitle")}>
          <PasskeySetup
            size="lg"
            code={passkeyCode()}
            onCodeChange={(value) => passkeyCode.set(value)}
            onCreate={submitPasskey}
            busy={busy()}
            error={error() || undefined}
            actionLabel={t("auth.bootstrap.passkey.action")}
            secondary={{
              label: t("auth.bootstrap.passkey.skip"),
              onPress: () => {
                error.set("");
                step.set("recovery");
              },
              disabled: busy(),
            }}
          />
        </EntryShell>
      </If>
      <If when={step() === "recovery"}>
        <EntryShell wide step={stepOf("recovery")} title={t("auth.bootstrap.recovery.title")} description={t("auth.bootstrap.recovery.subtitle")}>
          <RecoveryCodes size="lg" codes={codes()} confirmLabel={t("auth.bootstrap.recovery.cta")} onConfirm={() => step.set("photos")} />
        </EntryShell>
      </If>
      <If when={step() === "photos"}>
        <EntryShell wide step={stepOf("photos")} title={t("auth.bootstrap.photos.title")}>
          <Text class="text-sm text-fg-muted">{t("auth.bootstrap.photos.body")}</Text>
          <Button variant="primary" size="lg" fullWidth label={t("auth.bootstrap.photos.open")} onPress={props.onFinished} />
        </EntryShell>
      </If>
    </View>
  );
}
