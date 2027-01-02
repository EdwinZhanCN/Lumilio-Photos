// `/register`, web/'s RegisterPage (RegistrationForm over useRegistrationFlow):
// a username and password create the account and sign in; then the optional
// steps, TOTP first because a passkey may only be added once TOTP is on, and
// the recovery codes. Skipping TOTP skips all of them. The calls are first-run
// setup's (bootstrap/flow.ts): it registers the first admin the same way.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Field, PasswordInput, TextLink } from "lumilio-ui";
import { localizeAPIProblem } from "../../../lib/problem";
import { beginTotp, createAdminPasskey, enableTotp, passkeySupported, registerAdmin, UsernameTaken, type TotpSetup as TotpSetupData } from "../bootstrap/flow";
import { EntryShell } from "../EntryShell";
import { passwordProblem, usernameProblem } from "../policy";
import { PasskeySetup, PasswordStrength, RecoveryCodes, TotpSetup } from "../RegistrationFields";

type Step = "credentials" | "totp" | "passkey" | "recovery";

export function RegisterScreen(props: { onFinished: () => void; onSignIn: () => void }) {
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
      step.set("totp");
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
        <EntryShell title={t("auth.register.title")} description={t("auth.register.subtitle")}>
          <View class="gap-4">
            <Field
              label={t("auth.register.username")}
              placeholder={t("auth.register.usernamePlaceholder")}
              hint={t("auth.register.usernameHint")}
              error={usernameError()}
              maxLength={32}
              value={username()}
              autoComplete="username"
              onChange={(v) => username.set(v.trim().toLowerCase())}
            />
            <View class="gap-2">
              <PasswordInput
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
            <Text class="text-xs text-fg-muted">{t("auth.register.mfaOptionalNotice")}</Text>
            <If when={error()}>
              <Alert tone="danger">{error()}</Alert>
            </If>
            <Button variant="primary" fullWidth label={t("auth.register.submit")} pending={busy()} disabled={!username() || !password()} onPress={submitAccount} />
          </View>
          <View class="flex-row flex-wrap items-center gap-1">
            <Text class="text-sm text-fg-muted">{t("auth.register.haveAccount")}</Text>
            <TextLink label={t("auth.register.login")} onPress={props.onSignIn} />
          </View>
        </EntryShell>
      </If>
      <If when={step() === "totp"}>
        <EntryShell title={t("auth.register.totpTitle")} description={t("auth.register.totpSubtitle")}>
          <TotpSetup
            otpauthUri={totp()?.otpauth_uri ?? ""}
            secret={totp()?.secret ?? ""}
            code={code()}
            onCodeChange={(value) => code.set(value)}
            onVerify={submitTotp}
            busy={busy()}
            error={error() || undefined}
            verifyLabel={t("auth.register.verifyAndEnable")}
            secondary={{ label: t("auth.register.skipTotp"), onPress: props.onFinished, disabled: busy() }}
          />
        </EntryShell>
      </If>
      <If when={step() === "passkey"}>
        <EntryShell title={t("auth.register.passkeyStepTitle")} description={t("auth.register.passkeyStepSubtitle")}>
          <PasskeySetup
            code={passkeyCode()}
            onCodeChange={(value) => passkeyCode.set(value)}
            onCreate={submitPasskey}
            busy={busy()}
            error={error() || undefined}
            actionLabel={t("auth.register.passkeyAction")}
            secondary={{
              label: t("auth.register.skipPasskey"),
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
        <EntryShell title={t("auth.register.recoveryTitle")} description={t("auth.register.recoverySubtitle")}>
          <RecoveryCodes codes={codes()} confirmLabel={t("auth.register.finish")} checkboxLabel={t("auth.register.recoverySavedConfirm")} onConfirm={props.onFinished} />
        </EntryShell>
      </If>
    </View>
  );
}
