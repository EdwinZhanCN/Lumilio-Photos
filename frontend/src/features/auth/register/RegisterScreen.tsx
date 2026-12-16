// `/register`, web/'s RegisterPage (RegistrationForm over useRegistrationFlow):
// a username and password create the account and sign in; then the optional
// steps, TOTP first because a passkey may only be added once TOTP is on, and
// the recovery codes. Skipping TOTP skips all of them. The calls are first-run
// setup's (bootstrap/flow.ts): it registers the first admin the same way.
import { Image, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, Field, Heading } from "lumilio-ui";
import { Checkbox } from "lumilio-ui/controls";
import { localizeAPIProblem } from "../../../lib/problem";
import { beginTotp, createAdminPasskey, enableTotp, passkeySupported, registerAdmin, type TotpSetup } from "../bootstrap/flow";
import { qrSource } from "../qr";

type Step = "credentials" | "totp" | "passkey" | "recovery";

function Page(props: { title: string; description?: string; children: unknown }) {
  return (
    <View web={{ element: "main" }} class="w-full max-w-sm gap-4 self-center p-6">
      <Heading level={1}>{props.title}</Heading>
      {props.description ? <Text class="text-sm text-fg-muted">{props.description}</Text> : null}
      {props.children as never}
    </View>
  );
}

export function RegisterScreen(props: { onFinished: () => void; onSignIn: () => void }) {
  const step = signal<Step>("credentials");
  const username = signal("");
  const password = signal("");
  const confirm = signal("");
  const error = signal("");
  const busy = signal(false);
  const totp = signal<TotpSetup | null>(null);
  const showKey = signal(false);
  const code = signal("");
  const passkeyCode = signal("");
  const codes = signal<string[]>([]);
  const saved = signal(false);
  let registered = false;
  let passkeys = false;

  async function run(action: () => Promise<void>, fallback: string) {
    if (busy()) return;
    busy.set(true);
    error.set("");
    try {
      await action();
    } catch (failure) {
      error.set(localizeAPIProblem(failure, fallback));
    } finally {
      busy.set(false);
    }
  }

  const submitAccount = () => {
    if (password() !== confirm()) return error.set(t("auth.register.confirmPasswordHint"));
    void run(async () => {
      // The account exists once registered: a retry restarts only TOTP setup.
      if (!registered) {
        await registerAdmin(username(), password());
        registered = true;
      }
      totp.set(await beginTotp(password()));
      passkeys = await passkeySupported().catch(() => false);
      step.set("totp");
    }, t("auth.register.startError"));
  };
  const submitTotp = () =>
    void run(async () => {
      codes.set(await enableTotp(totp()!, code()));
      // Enabling TOTP spends this code; the passkey asks for a fresh one.
      passkeyCode.set("");
      step.set(passkeys ? "passkey" : "recovery");
    }, t("auth.register.totpSetupCompleteError"));
  const submitPasskey = () =>
    void run(async () => {
      await createAdminPasskey(password(), passkeyCode());
      step.set("recovery");
    }, t("auth.register.passkeyVerifyError"));

  return (
    <View class="flex-1">
      {step() === "credentials" ? (
        <Page title={t("auth.register.title")} description={t("auth.register.subtitle")}>
          <View class="gap-4">
            <Field label={t("auth.register.username")} placeholder={t("auth.register.usernamePlaceholder")} value={username()} autoComplete="username" autoFocus onChange={(v) => username.set(v.trim().toLowerCase())} />
            <Field label={t("auth.register.password")} value={password()} masked autoComplete="new-password" onChange={(v) => password.set(v)} />
            <Field
              label={t("auth.register.confirmPassword")}
              placeholder={t("auth.register.confirmPasswordPlaceholder")}
              value={confirm()}
              masked
              autoComplete="new-password"
              error={error() || undefined}
              onChange={(v) => confirm.set(v)}
              onSubmit={submitAccount}
            />
            <Text class="text-xs text-fg-muted">{t("auth.register.mfaOptionalNotice")}</Text>
            <Button variant="primary" label={t("auth.register.submit")} disabled={busy() || !username() || !password()} onPress={submitAccount} />
            <View class="flex-row items-center justify-center gap-1">
              <Text class="text-sm text-fg-muted">{t("auth.register.haveAccount")}</Text>
              <View role="link" accessibilityLabel={t("auth.register.login")} onPress={props.onSignIn}>
                <Text class="text-sm font-medium text-accent-text">{t("auth.register.login")}</Text>
              </View>
            </View>
          </View>
        </Page>
      ) : step() === "totp" ? (
        <Page title={t("auth.register.totpTitle")} description={t("auth.register.totpSubtitle")}>
          <View class="gap-4">
            {totp() ? (
              <View role="image" accessibilityLabel={t("auth.mfa.qrAlt")} style={{ width: 176, height: 176 }}>
                <Image src={qrSource(totp()!.otpauth_uri)} style={{ width: 176, height: 176 }} />
              </View>
            ) : null}
            <Button variant="ghost" size="sm" label={showKey() ? t("auth.bootstrap.totp.setup.hideKey") : t("auth.bootstrap.totp.setup.showKey")} onPress={() => showKey.set(!showKey())} />
            {showKey() ? <View selectable><Text class="font-mono text-sm text-fg">{totp()?.secret ?? ""}</Text></View> : null}
            <Field
              label={t("auth.bootstrap.totp.setup.enterCode")}
              value={code()}
              inputMode="numeric"
              maxLength={6}
              autoComplete="one-time-code"
              error={error() || undefined}
              onChange={(v) => code.set(v.replace(/\D/g, "").slice(0, 6))}
            />
            <Button variant="primary" label={t("auth.register.verifyAndEnable")} disabled={busy() || code().length < 6} onPress={submitTotp} />
            <Button variant="ghost" label={t("auth.register.skipTotp")} disabled={busy()} onPress={props.onFinished} />
          </View>
        </Page>
      ) : step() === "passkey" ? (
        <Page title={t("auth.register.passkeyStepTitle")} description={t("auth.register.passkeyStepSubtitle")}>
          <View class="gap-4">
            <Field
              label={t("auth.register.passkeySecurityCode")}
              value={passkeyCode()}
              inputMode="numeric"
              maxLength={6}
              error={error() || undefined}
              onChange={(v) => passkeyCode.set(v.replace(/\D/g, "").slice(0, 6))}
            />
            <Button variant="primary" label={t("auth.register.passkeyAction")} disabled={busy() || passkeyCode().length < 6} onPress={submitPasskey} />
            <Button variant="ghost" label={t("auth.register.skipPasskey")} disabled={busy()} onPress={() => step.set("recovery")} />
          </View>
        </Page>
      ) : (
        <Page title={t("auth.register.recoveryTitle")} description={t("auth.register.recoverySubtitle")}>
          <View class="gap-4">
            <View testID="recovery-codes" selectable class="flex-row flex-wrap gap-2 rounded-md bg-bg-sunken p-3">
              {codes().map((value) => <Text class="w-40 font-mono text-sm text-fg">{value}</Text>)}
            </View>
            <Checkbox label={t("auth.register.recoverySavedConfirm")} checked={saved()} onChange={(v) => saved.set(v)} />
            <Button variant="primary" label={t("auth.register.finish")} disabled={!saved()} onPress={props.onFinished} />
          </View>
        </Page>
      )}
    </View>
  );
}
