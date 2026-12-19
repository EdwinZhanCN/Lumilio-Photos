// web/'s two-factor page (auth/flows/mfa) on nsh, reached from Settings →
// Account. Off: Set up two-factor asks for the current password, shows the QR
// and setup key, takes a code, and shows the new recovery codes. On:
// regenerate the recovery codes or disable two-factor, each confirmed with the
// password and a current factor (an authenticator or a recovery code). Every
// change returns a replacement session, which is adopted. `?mfa=setup` starts
// the setup and `?action=disable|regenerate` opens that action, as web/'s
// links do. Each state is one EntryShell (on the EntryColumn), its actions
// stacked full width.
import { signal, Text, untracked, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Field, PasswordInput, Spinner } from "lumilio-ui";
import { SegmentedControl } from "lumilio-ui/controls";
import { tn } from "../../../lib/i18n";
import { localizeAPIProblem } from "../../../lib/problem";
import { api, session } from "../../../lib/session";
import { EntryShell } from "../EntryShell";
import { RecoveryCodes, TotpSetup } from "../RegistrationFields";

type Status = { totp_enabled: boolean; passkey_count: number; recovery_codes_remaining: number };
type Setup = { setup_token: string; otpauth_uri: string; secret: string };
type Action = "setup" | "disable" | "regenerate" | null;
type Method = "totp" | "recovery_code";

export function MFAPage(props: { path: string; navigate: (path: string) => void }) {
  const query = untracked(() => new URLSearchParams(props.path.split("?")[1] ?? ""));
  const status = signal<Status | null>(null);
  const action = signal<Action>(null);
  const setup = signal<Setup | null>(null);
  const codes = signal<string[]>([]);
  const password = signal("");
  const factorCode = signal("");
  const method = signal<Method>("totp");
  const code = signal("");
  const error = signal("");
  const busy = signal(false);
  const backTo = "/settings/account";

  const load = () =>
    api.GET("/api/v1/auth/mfa", {}).then(({ data }) => {
      const next = (data as Status | undefined) ?? null;
      status.set(next);
      return next;
    });
  void load().then((current) => {
    if (!current) return;
    const requested = query.get("action");
    if (!current.totp_enabled && query.get("mfa") === "setup") action.set("setup");
    else if (current.totp_enabled && (requested === "disable" || requested === "regenerate")) action.set(requested);
  });

  const reset = () => {
    action.set(null);
    password.set("");
    factorCode.set("");
    method.set("totp");
    error.set("");
  };
  async function run(work: () => Promise<void>, fallback: string) {
    if (busy()) return;
    busy.set(true);
    error.set("");
    try {
      await work();
    } catch (cause) {
      error.set(cause instanceof Error && !("type" in cause) ? cause.message : localizeAPIProblem(cause, fallback));
    } finally {
      busy.set(false);
    }
  }
  async function securityToken(purpose: string) {
    const enabled = status()?.totp_enabled;
    const { data, error: problem } = await api.POST("/api/v1/auth/security/verify", {
      body: { current_password: password(), ...(enabled ? { code: factorCode(), method: method() } : {}), purpose } as never,
    });
    const token = (data as { security_token?: string } | undefined)?.security_token;
    if (!token) throw problem ?? new Error(t("settings.account.mfa.securityVerificationError"));
    return token;
  }
  const adopt = (payload: { session?: { token?: string; csrfToken?: string } } | undefined, fallback: string) => {
    if (!payload?.session) throw new Error(fallback);
    session.adopt(payload.session as never);
  };
  const begin = () =>
    run(async () => {
      const token = await securityToken("totp_setup");
      const { data, error: problem } = await api.POST("/api/v1/auth/mfa/totp/setup", { body: { security_token: token } });
      if (!(data as Setup | undefined)?.setup_token) throw problem;
      setup.set(data as Setup);
      code.set("");
      codes.set([]);
      reset();
    }, t("settings.account.mfa.setupError"));
  const enable = () =>
    run(async () => {
      try {
        const { data, error: problem } = await api.POST("/api/v1/auth/mfa/totp/enable", { body: { setup_token: setup()!.setup_token, code: code() } });
        const payload = data as { status?: Status; session?: { token?: string; csrfToken?: string }; recovery_codes?: string[] } | undefined;
        if (!payload) throw problem;
        if (payload.status?.totp_enabled !== true || !payload.recovery_codes?.length) throw new Error(t("settings.account.mfa.enableError"));
        adopt(payload, t("settings.account.mfa.enableError"));
        codes.set(payload.recovery_codes);
        setup.set(null);
        code.set("");
        await load();
      } catch (failure) {
        // web/'s handleEnable: a refused code is cleared for the next one.
        code.set("");
        throw failure;
      }
    }, t("settings.account.mfa.enableError"));
  const disable = () =>
    run(async () => {
      const token = await securityToken("totp_disable");
      const { data, error: problem } = await api.POST("/api/v1/auth/mfa/totp/disable", { body: { security_token: token } });
      if (!data) throw problem;
      adopt(data as never, t("settings.account.mfa.disableError"));
      reset();
      codes.set([]);
      await load();
    }, t("settings.account.mfa.disableError"));
  const regenerate = () =>
    run(async () => {
      const token = await securityToken("recovery_regenerate");
      const { data, error: problem } = await api.POST("/api/v1/auth/mfa/recovery-codes/regenerate", { body: { security_token: token } });
      if (!data) throw problem;
      adopt(data as never, t("settings.account.mfa.regenerateError"));
      codes.set((data as { recovery_codes?: string[] }).recovery_codes ?? []);
      reset();
      await load();
    }, t("settings.account.mfa.regenerateError"));

  const back = (label: string) => <Button variant="ghost" fullWidth label={label} onPress={() => props.navigate(backTo)} />;
  const errorAlert = () => (
    <If when={error()}>
      <Alert tone="danger">{error()}</Alert>
    </If>
  );
  const passwordField = () => (
    <PasswordInput
      label={t("settings.account.mfa.currentPassword")}
      showPasswordLabel={t("ui.showPassword")}
      hidePasswordLabel={t("ui.hidePassword")}
      autoComplete="current-password"
      value={password()}
      onChange={(value) => password.set(value)}
    />
  );
  // web/'s existingFactor: which factor, as a labelled segmented control, then its code.
  const factorFields = () => (
    <>
      <View class="gap-1.5">
        <Text accessibilityElementsHidden class="text-xs font-medium text-fg-muted">{t("auth.mfa.existingFactor")}</Text>
        <SegmentedControl
          label={t("auth.mfa.existingFactor")}
          value={method()}
          onChange={(value) => {
            method.set(value as Method);
            factorCode.set("");
          }}
          options={[
            { value: "totp", title: t("auth.mfa.totpCode") },
            { value: "recovery_code", title: t("auth.mfa.recoveryCode") },
          ]}
        />
      </View>
      <Field
        label={t("auth.mfa.existingFactorCode")}
        required
        inputMode={method() === "totp" ? "numeric" : "text"}
        autoComplete="one-time-code"
        value={factorCode()}
        onChange={(value) => factorCode.set(value)}
      />
    </>
  );
  const confirmReady = () => password().length > 0 && factorCode().trim().length > 0;

  return (
    <View class="min-h-0 flex-1">
      <If when={status() === null}>
        <EntryShell title={t("auth.mfa.introTitle")}>
          <View class="flex-row items-center gap-2">
            <Spinner size={16} label={t("common.loading")} />
            <Text class="text-sm text-fg-muted">{t("common.loading")}</Text>
          </View>
        </EntryShell>
      </If>
      <If when={status() !== null && codes().length > 0}>
        <EntryShell title={t("settings.account.mfa.recoveryCodesTitle")} description={t("auth.mfa.recoverySubtitle")}>
          <RecoveryCodes
            codes={codes()}
            confirmLabel={t("common.done")}
            checkboxLabel={t("auth.register.recoverySavedConfirm")}
            onConfirm={() => props.navigate(backTo)}
          />
        </EntryShell>
      </If>
      <If when={status() !== null && codes().length === 0 && action() === "setup"}>
        <EntryShell title={t("auth.mfa.confirmSetup")} description={t("auth.mfa.confirmSetupSubtitle")}>
          <View class="gap-4">
            {passwordField()}
            <If when={status()?.totp_enabled}>{factorFields()}</If>
            {errorAlert()}
            <Button variant="primary" fullWidth label={t("auth.mfa.continueSetup")} pending={busy()} disabled={!password()} onPress={() => void begin()} />
            <Button variant="ghost" fullWidth label={t("common.cancel")} onPress={reset} />
          </View>
        </EntryShell>
      </If>
      <If when={status() !== null && codes().length === 0 && action() === null && setup() !== null}>
        <EntryShell title={t("auth.mfa.setupTitle")} description={t("auth.mfa.setupSubtitle")}>
          <TotpSetup
            otpauthUri={setup()?.otpauth_uri ?? ""}
            secret={setup()?.secret ?? ""}
            code={code()}
            onCodeChange={(value) => code.set(value)}
            onVerify={() => void enable()}
            busy={busy()}
            error={error() || undefined}
            verifyLabel={t("settings.account.mfa.enableButton")}
          />
          {back(t("common.cancel"))}
        </EntryShell>
      </If>
      <If when={status() !== null && codes().length === 0 && setup() === null && action() === "disable"}>
        <EntryShell title={t("settings.account.mfa.confirmDisable")} description={t("auth.mfa.disableSubtitle")}>
          <View class="gap-4">
            {passwordField()}
            {factorFields()}
            {errorAlert()}
            <Button variant="danger" fullWidth label={t("settings.account.mfa.confirmDisable")} pending={busy()} disabled={!confirmReady()} onPress={() => void disable()} />
            <Button variant="ghost" fullWidth label={t("common.cancel")} onPress={reset} />
          </View>
        </EntryShell>
      </If>
      <If when={status() !== null && codes().length === 0 && setup() === null && action() === "regenerate"}>
        <EntryShell title={t("settings.account.mfa.regenerateTitle")} description={t("auth.mfa.regenerateSubtitle")}>
          <View class="gap-4">
            {passwordField()}
            {factorFields()}
            {errorAlert()}
            <Button variant="primary" fullWidth label={t("settings.account.mfa.confirmRegenerate")} pending={busy()} disabled={!confirmReady()} onPress={() => void regenerate()} />
            <Button variant="ghost" fullWidth label={t("common.cancel")} onPress={reset} />
          </View>
        </EntryShell>
      </If>
      <If when={status() !== null && codes().length === 0 && setup() === null && action() === null && status()!.totp_enabled}>
        <EntryShell title={t("auth.mfa.enabledTitle")} description={tn("settings.account.mfa.remainingCodes", status()?.recovery_codes_remaining ?? 0)}>
          <View class="gap-3">
            {errorAlert()}
            <Button variant="primary" fullWidth label={t("settings.account.mfa.regenerateButton")} onPress={() => action.set("regenerate")} />
            <Button variant="ghost" fullWidth label={t("settings.account.mfa.disableButton")} onPress={() => action.set("disable")} />
            {back(t("auth.mfa.backToSettings"))}
          </View>
        </EntryShell>
      </If>
      <If when={status() !== null && codes().length === 0 && setup() === null && action() === null && !status()!.totp_enabled}>
        <EntryShell title={t("auth.mfa.introTitle")} description={t("auth.mfa.introSubtitle")}>
          <View class="gap-3">
            {errorAlert()}
            <Button variant="primary" fullWidth label={t("settings.account.mfa.beginSetup")} onPress={() => action.set("setup")} />
            {back(t("auth.mfa.backToSettings"))}
          </View>
        </EntryShell>
      </If>
    </View>
  );
}
