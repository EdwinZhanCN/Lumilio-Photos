// Two-step password sign-in with the MFA step, as web/'s LoginFlow: username,
// Continue, password, Sign in, then a 6-digit code (or a recovery code).
// Continue asks the Server what the account offers: a passkey step when the
// account has one and this browser and deployment can use it.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, Field, Heading } from "lumilio-ui";
import { localizeAPIProblem } from "../../lib/problem";
import { passkeySupported } from "./bootstrap/flow";
import { completePasswordChange, loginOptions, signIn, signInWithPasskey, verifyMFA, type MFAMethod } from "./state";

export function LoginScreen(props: { onSignedIn: () => void; onRegister?: () => void; notice?: string }) {
  const username = signal("");
  const password = signal("");
  const step = signal<"username" | "passkey" | "password" | "mfa" | "passwordChange">("username");
  const changeToken = signal("");
  const newPassword = signal("");
  const confirmPassword = signal("");
  const error = signal("");
  const busy = signal(false);
  const challenge = signal<{ token: string; methods: string[] } | null>(null);
  const method = signal<MFAMethod>("totp");
  const code = signal("");

  async function run(action: () => Promise<Awaited<ReturnType<typeof signIn>>>, fallback: string) {
    if (busy()) return;
    busy.set(true);
    error.set("");
    try {
      const result = await action();
      if (result.status === "signedIn") props.onSignedIn();
      else if (result.status === "passwordChange") {
        changeToken.set(result.token);
        step.set("passwordChange");
      } else if (result.status === "mfa") {
        challenge.set({ token: result.mfaToken, methods: result.methods });
        method.set(result.methods.includes("totp") ? "totp" : "recovery_code");
        step.set("mfa");
      } else error.set(localizeAPIProblem(result.problem, fallback));
    } catch (failure) {
      error.set(localizeAPIProblem(failure, t("apiErrors.service.unavailable")));
    } finally {
      busy.set(false);
    }
  }
  const identify = async () => {
    if (!username() || busy()) return;
    busy.set(true);
    error.set("");
    try {
      const options = await loginOptions(username());
      step.set(options.passkey && (await passkeySupported().catch(() => false)) ? "passkey" : "password");
    } catch (failure) {
      error.set(localizeAPIProblem(failure, t("auth.login.optionsError")));
    } finally {
      busy.set(false);
    }
  };
  const submitPasskey = () => void run(() => signInWithPasskey(username()), t("auth.login.passkeyUnavailable"));
  const submitPassword = () => void run(() => signIn(username(), password()), t("apiErrors.auth.invalidCredentials"));
  const submitCode = (value = code()) => void run(() => verifyMFA(challenge()!.token, value, method()), t("apiErrors.auth.mfaInvalid"));
  const submitNewPassword = () => {
    if (newPassword() !== confirmPassword()) {
      error.set(t("auth.requiredPasswordChange.mismatch"));
      return;
    }
    void run(() => completePasswordChange(changeToken(), newPassword()), t("auth.requiredPasswordChange.error"));
  };

  return (
    <View web={{ element: "main" }} class="w-full max-w-sm gap-4 self-center p-6">
      {step() === "passwordChange" ? (
        <View class="gap-4">
          <Heading level={1}>{t("auth.requiredPasswordChange.title")}</Heading>
          <Field label={t("auth.requiredPasswordChange.newPassword")} value={newPassword()} masked autoComplete="new-password" autoFocus onChange={(v) => newPassword.set(v)} />
          <Field
            label={t("auth.requiredPasswordChange.confirmPassword")}
            value={confirmPassword()}
            masked
            autoComplete="new-password"
            error={error() || undefined}
            onChange={(v) => confirmPassword.set(v)}
            onSubmit={submitNewPassword}
          />
          <Button variant="primary" label={t("auth.requiredPasswordChange.submit")} disabled={busy() || !newPassword() || !confirmPassword()} onPress={submitNewPassword} />
        </View>
      ) : step() === "passkey" ? (
        <View class="gap-4">
          <Heading level={1}>{t("auth.login.title")}</Heading>
          <Text class="text-sm text-fg-muted">{t("auth.login.passkeySubtitle", { username: username() })}</Text>
          {error() ? <Text role="alert" class="text-sm text-danger">{error()}</Text> : null}
          <Button variant="primary" leadingIcon="lucide/fingerprint-pattern" label={t("auth.login.passkeySubmit")} disabled={busy()} onPress={submitPasskey} />
          <Button variant="ghost" label={t("auth.login.usePasswordInstead")} onPress={() => { error.set(""); step.set("password"); }} />
          <Button variant="ghost" label={t("auth.login.backToSignIn")} onPress={() => { error.set(""); step.set("username"); }} />
        </View>
      ) : step() === "mfa" ? (
        <View class="gap-4">
          <Heading level={1}>{method() === "totp" ? t("auth.login.verifyTitle") : t("auth.login.recoveryTitle")}</Heading>
          <Text class="text-sm text-fg-muted">
            {method() === "totp" ? t("auth.login.verifyPrompt", { name: username() }) : t("auth.login.recoveryHint")}
          </Text>
          {method() === "totp" ? (
            <Field
              label={t("auth.mfa.totpCode")}
              value={code()}
              inputMode="numeric"
              maxLength={6}
              autoComplete="one-time-code"
              autoFocus
              error={error() || undefined}
              onChange={(value) => {
                const digits = value.replace(/\D/g, "").slice(0, 6);
                code.set(digits);
                // Submits on the sixth digit, as web/'s OneTimeCodeInput does.
                if (digits.length === 6) submitCode(digits);
              }}
            />
          ) : (
            <Field
              label={t("auth.login.recoveryCode")}
              value={code()}
              placeholder="xxxxx-xxxxx"
              autoComplete="one-time-code"
              autoFocus
              error={error() || undefined}
              onChange={(value) => code.set(value)}
              onSubmit={() => submitCode()}
            />
          )}
          <Button
            variant="primary"
            label={method() === "totp" ? t("auth.login.verifyButton") : t("auth.login.useRecoveryCode")}
            disabled={busy() || (method() === "totp" ? code().length < 6 : code().trim().length < 8)}
            onPress={() => submitCode()}
          />
          {challenge()?.methods.includes("recovery_code") ? (
            <Button
              variant="ghost"
              label={method() === "totp" ? t("auth.login.useRecoveryCodeInstead") : t("auth.login.useAuthenticatorCode")}
              onPress={() => { code.set(""); method.set(method() === "totp" ? "recovery_code" : "totp"); }}
            />
          ) : null}
          <Button
            variant="ghost"
            label={t("auth.login.backToSignIn")}
            onPress={() => { code.set(""); error.set(""); challenge.set(null); step.set("password"); }}
          />
        </View>
      ) : (
        <View class="gap-4">
          <Heading level={1}>{t("auth.login.title")}</Heading>
          {props.notice ? <Text role="alert" class="text-sm text-danger">{props.notice}</Text> : null}
          <Field
            label={t("auth.login.username")}
            value={username()}
            autoComplete="username"
            autoFocus
            onChange={(value) => username.set(value)}
            error={step() === "username" ? error() || undefined : undefined}
            onSubmit={() => void identify()}
          />
          {step() === "username" ? (
            <Button variant="primary" label={t("auth.login.continue")} disabled={!username() || busy()} onPress={() => void identify()} />
          ) : (
            <View class="gap-4">
              <Field
                label={t("auth.login.password")}
                value={password()}
                masked
                autoComplete="current-password"
                autoFocus
                error={error() || undefined}
                onChange={(value) => password.set(value)}
                onSubmit={submitPassword}
              />
              <Button variant="primary" label={t("auth.login.signIn")} disabled={!password() || busy()} onPress={submitPassword} />
            </View>
          )}
        </View>
      )}
      {/* web/'s LoginFlow: "New to Lumilio Photos? Create an account". */}
      {props.onRegister && step() === "username" ? (
        <View class="flex-row items-center justify-center gap-1">
          <Text class="text-sm text-fg-muted">{t("auth.login.registerPrompt")}</Text>
          <View role="link" accessibilityLabel={t("auth.login.register")} onPress={props.onRegister}>
            <Text class="text-sm font-medium text-accent-text">{t("auth.login.register")}</Text>
          </View>
        </View>
      ) : null}
    </View>
  );
}
