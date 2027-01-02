// web/'s LoginFlow: the username, Continue, then a passkey (when the account
// has one and this browser and deployment can use it) or the password, then
// the second factor (a 6-digit code that submits itself, or a recovery code),
// and a required password change. Each step is an EntryShell with the
// unencrypted-connection notice; a failure is a danger Alert above the step's
// action. Only the lumilio-ui index: this is the first screen (P8).
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Field, PasswordInput, TextLink } from "lumilio-ui";
import { localizeAPIProblem } from "../../lib/problem";
import { passkeysAvailable } from "../../platform/webauthn";
import { BrowserSecurityNotice, EntryShell, OneTimeCodeInput } from "./EntryShell";
import { passwordProblem } from "./policy";
import { browserCapabilities, completePasswordChange, leftBehind, loginOptions, signIn, signInWithPasskey, verifyMFA, type BrowserCapabilities, type MFAMethod, type User } from "./state";

const USERNAME_MIN_LENGTH = 3;

/** Why an account's passkey cannot be used here (web/'s passkeyEnvironmentReason). */
function passkeyEnvironmentReason(reason: BrowserCapabilities["passkey_unavailable_reason"]): string {
  switch (reason) {
    case "disabled":
      return t("auth.passkeyEnvironment.disabled");
    case "secure_origin_required":
      return t("auth.passkeyEnvironment.secureOriginRequired");
    case "domain_required":
      return t("auth.passkeyEnvironment.domainRequired");
    case "invalid_request_origin":
      return t("auth.passkeyEnvironment.invalidOrigin");
    default:
      return "";
  }
}

export function LoginScreen(props: { onSignedIn: () => void; onRegister?: () => void; notice?: string }) {
  const username = signal("");
  const password = signal("");
  const step = signal<"username" | "passkey" | "password" | "mfa" | "passwordChange">("username");
  const changeToken = signal("");
  const newPassword = signal("");
  const confirmPassword = signal("");
  const mismatch = signal(false);
  // What the Server would refuse is said from the first try to submit on, until it is put right.
  const newPasswordChecked = signal(false);
  const newPasswordError = () => (newPasswordChecked() && passwordProblem(newPassword())) || undefined;
  const error = signal("");
  const busy = signal(false);
  // web/'s passkeyUnsupportedNote: the account has a passkey this browser or deployment cannot use.
  const passkeyNote = signal("");
  const challenge = signal<{ token: string; methods: string[]; user?: User } | null>(null);
  const method = signal<MFAMethod>("totp");
  const code = signal("");

  const usernameValid = () => username().trim().length >= USERNAME_MIN_LENGTH;
  // A refused refresh's notice is the first step's error until the next
  // attempt clears it (web/'s AUTH_IDLE on Continue).
  const noticeShown = signal(true);
  const shownError = () => error() || (step() === "username" && noticeShown() ? (props.notice ?? (leftBehind() ? t("apiErrors.auth.notForgotten") : "")) : "");
  const errorAlert = () => (
    <If when={shownError()}>
      <Alert tone="danger">{shownError()}</Alert>
    </If>
  );
  const displayName = () => challenge()?.user?.display_name || challenge()?.user?.username || username();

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
        challenge.set({ token: result.mfaToken, methods: result.methods, user: result.user });
        method.set(result.methods.includes("totp") ? "totp" : ((result.methods[0] as MFAMethod | undefined) ?? "totp"));
        code.set("");
        step.set("mfa");
      } else {
        error.set(localizeAPIProblem(result.problem, fallback));
        // web/'s handleVerifyMFA: a refused code is cleared for the next one.
        if (step() === "mfa") code.set("");
      }
    } catch (failure) {
      error.set(localizeAPIProblem(failure, t("apiErrors.service.unavailable")));
      if (step() === "mfa") code.set("");
    } finally {
      busy.set(false);
    }
  }
  const goToIdentify = () => {
    password.set("");
    passkeyNote.set("");
    challenge.set(null);
    code.set("");
    method.set("totp");
    error.set("");
    step.set("username");
  };
  const goToPassword = (note = "") => {
    password.set("");
    passkeyNote.set(note);
    error.set("");
    step.set("password");
  };
  const identify = async () => {
    if (busy()) return;
    error.set("");
    noticeShown.set(false);
    passkeyNote.set("");
    if (!usernameValid()) return error.set(t("auth.login.usernameRequired"));
    busy.set(true);
    try {
      const options = await loginOptions(username());
      const capabilities = await browserCapabilities();
      const environment = capabilities?.passkey_available === true;
      const browser = passkeysAvailable();
      if (options.passkey && environment && browser) {
        step.set("passkey");
        return;
      }
      goToPassword(!options.passkey ? "" : !environment ? passkeyEnvironmentReason(capabilities?.passkey_unavailable_reason) : !browser ? t("auth.passkeySupport.browserOnly") : "");
    } catch (failure) {
      error.set(localizeAPIProblem(failure, t("auth.login.optionsError")));
    } finally {
      busy.set(false);
    }
  };
  const submitPasskey = () => void run(() => signInWithPasskey(username()), t("auth.login.passkeyUnavailable"));
  const submitPassword = () => {
    if (password()) void run(() => signIn(username(), password()), t("apiErrors.auth.invalidCredentials"));
  };
  const codeReady = () => (method() === "totp" ? code().length >= 6 : code().trim().length >= 8);
  const submitCode = (value = code()) => void run(() => verifyMFA(challenge()!.token, value, method()), t("apiErrors.auth.mfaInvalid"));
  const submitNewPassword = () => {
    if (!newPassword()) return;
    // web/ checks the match on submit (the confirm field's validity).
    mismatch.set(newPassword() !== confirmPassword());
    newPasswordChecked.set(true);
    error.set("");
    if (mismatch() || newPasswordError()) return;
    void run(() => completePasswordChange(changeToken(), newPassword()), t("auth.requiredPasswordChange.error"));
  };
  const backToUsername = () => <Button variant="ghost" fullWidth leadingIcon="lucide/arrow-left" label={t("auth.login.backToUsername")} onPress={goToIdentify} />;

  return (
    <View class="min-h-0 flex-1">
      <If when={step() === "username"}>
        <EntryShell title={t("auth.login.title")} description={t("auth.login.identifySubtitle")}>
          <BrowserSecurityNotice />
          <View class="gap-4">
            <Field
              label={t("auth.login.username")}
              placeholder={t("auth.login.usernamePlaceholder")}
              hint={t("auth.login.usernameHint")}
              value={username()}
              autoComplete="username"
              autoFocus
              maxLength={32}
              onChange={(value) => username.set(value.toLowerCase())}
              onSubmit={() => void identify()}
            />
            {errorAlert()}
            <Button variant="primary" fullWidth label={t("auth.login.continue")} pending={busy()} disabled={!usernameValid()} onPress={() => void identify()} />
          </View>
          {/* web/'s LoginFlow: "New to Lumilio Photos? Create an account",
              while the Server takes registrations. */}
          <If when={props.onRegister}>
            <View class="flex-row flex-wrap items-center gap-1">
              <Text class="text-sm text-fg-muted">{t("auth.login.registerPrompt")}</Text>
              <TextLink label={t("auth.login.register")} onPress={() => props.onRegister?.()} />
            </View>
          </If>
        </EntryShell>
      </If>
      <If when={step() === "passkey"}>
        <EntryShell title={t("auth.login.title")} description={t("auth.login.passkeySubtitle", { username: username() })}>
          <BrowserSecurityNotice />
          {errorAlert()}
          <Button variant="secondary" fullWidth leadingIcon="lucide/fingerprint-pattern" label={t("auth.login.passkeySubmit")} pending={busy()} onPress={submitPasskey} />
          <View class="gap-1">
            <Button variant="ghost" fullWidth label={t("auth.login.usePasswordInstead")} onPress={() => goToPassword()} />
            {backToUsername()}
          </View>
        </EntryShell>
      </If>
      <If when={step() === "password"}>
        <EntryShell title={t("auth.login.title")} description={t("auth.login.passwordSubtitle", { username: username() })}>
          <BrowserSecurityNotice />
          <If when={passkeyNote()}>
            <Alert tone="neutral">{passkeyNote()}</Alert>
          </If>
          <View class="gap-4">
            <PasswordInput
              label={t("auth.login.password")}
              showPasswordLabel={t("ui.showPassword")}
              hidePasswordLabel={t("ui.hidePassword")}
              value={password()}
              autoComplete="current-password"
              autoFocus
              onChange={(value) => password.set(value)}
              onSubmit={submitPassword}
            />
            {errorAlert()}
            <Button variant="primary" fullWidth label={t("auth.login.signIn")} pending={busy()} disabled={!password()} onPress={submitPassword} />
          </View>
          {backToUsername()}
        </EntryShell>
      </If>
      <If when={step() === "mfa"}>
        <EntryShell
          title={method() === "totp" ? t("auth.login.verifyTitle") : t("auth.login.recoveryTitle")}
          description={method() === "totp" ? t("auth.login.verifyPrompt", { name: displayName() }) : t("auth.login.recoveryHint")}
        >
          <BrowserSecurityNotice />
          <View class="gap-4">
            <If
              when={method() === "totp"}
              else={
                <Field
                  label={t("auth.login.recoveryCode")}
                  value={code()}
                  placeholder="xxxxx-xxxxx"
                  autoComplete="one-time-code"
                  autoFocus
                  onChange={(value) => code.set(value)}
                  onSubmit={() => {
                    if (codeReady()) submitCode();
                  }}
                />
              }
            >
              <OneTimeCodeInput
                label={t("auth.mfa.totpCode")}
                value={code()}
                autoFocus
                onValueChange={(value) => code.set(value)}
                onComplete={(value) => submitCode(value)}
                onSubmit={() => {
                  if (codeReady()) submitCode();
                }}
              />
            </If>
            {errorAlert()}
            <Button
              variant="primary"
              fullWidth
              label={method() === "totp" ? t("auth.login.verifyButton") : t("auth.login.useRecoveryCode")}
              pending={busy()}
              disabled={!codeReady()}
              onPress={() => submitCode()}
            />
          </View>
          <View class="gap-1">
            <If when={challenge()?.methods.includes("recovery_code")}>
              <Button
                variant="ghost"
                fullWidth
                label={method() === "totp" ? t("auth.login.useRecoveryCodeInstead") : t("auth.login.useAuthenticatorCode")}
                onPress={() => {
                  code.set("");
                  method.set(method() === "totp" ? "recovery_code" : "totp");
                }}
              />
            </If>
            <Button
              variant="ghost"
              fullWidth
              leadingIcon="lucide/arrow-left"
              label={t("auth.login.backToSignIn")}
              onPress={() => {
                challenge.set(null);
                code.set("");
                method.set("totp");
                error.set("");
                step.set("password");
              }}
            />
          </View>
        </EntryShell>
      </If>
      <If when={step() === "passwordChange"}>
        {/* web/'s RequiredPasswordChangeFlow (its own route there). */}
        <EntryShell title={t("auth.requiredPasswordChange.title")} description={t("auth.requiredPasswordChange.description")} detail={username()}>
          <View class="gap-4">
            <PasswordInput
              label={t("auth.requiredPasswordChange.newPassword")}
              hint={t("auth.requiredPasswordChange.passwordHint")}
              error={newPasswordError()}
              showPasswordLabel={t("ui.showPassword")}
              hidePasswordLabel={t("ui.hidePassword")}
              required
              maxLength={72}
              value={newPassword()}
              autoComplete="new-password"
              autoFocus
              onChange={(value) => newPassword.set(value)}
            />
            <PasswordInput
              label={t("auth.requiredPasswordChange.confirmPassword")}
              showPasswordLabel={t("ui.showPassword")}
              hidePasswordLabel={t("ui.hidePassword")}
              required
              maxLength={72}
              value={confirmPassword()}
              autoComplete="new-password"
              error={mismatch() ? t("auth.requiredPasswordChange.mismatch") : undefined}
              onChange={(value) => {
                mismatch.set(false);
                confirmPassword.set(value);
              }}
              onSubmit={submitNewPassword}
            />
            {errorAlert()}
            <Button variant="primary" fullWidth label={t("auth.requiredPasswordChange.submit")} pending={busy()} disabled={!newPassword() || !confirmPassword()} onPress={submitNewPassword} />
          </View>
        </EntryShell>
      </If>
    </View>
  );
}
