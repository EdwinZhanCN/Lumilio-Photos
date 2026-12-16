// web/'s two-factor page (auth/flows/mfa) on nsh, reached from Settings →
// Account. Off: Set up TOTP asks for the current password, shows the QR and
// setup key, takes a code, and shows the new recovery codes. On: regenerate
// the recovery codes or disable TOTP, each confirmed with the password and a
// current factor (an authenticator or a recovery code). Every change returns
// a replacement session, which is adopted. `?mfa=setup` starts the setup and
// `?action=disable|regenerate` opens that action, as web/'s links do.
import { Image, signal, Text, untracked, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Field, Heading, Spinner } from "lumilio-ui";
import { Checkbox, SegmentedControl } from "lumilio-ui/controls";
import { tn } from "../../../lib/i18n";
import { localizeAPIProblem } from "../../../lib/problem";
import { api, session } from "../../../lib/session";
import { qrSource } from "../qr";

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
  const saved = signal(false);
  const password = signal("");
  const factorCode = signal("");
  const method = signal<Method>("totp");
  const code = signal("");
  const showKey = signal(false);
  const error = signal("");
  const busy = signal(false);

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
      reset();
    }, t("settings.account.mfa.setupError"));
  const enable = () =>
    run(async () => {
      const { data, error: problem } = await api.POST("/api/v1/auth/mfa/totp/enable", { body: { setup_token: setup()!.setup_token, code: code() } });
      const payload = data as { status?: Status; session?: { token?: string; csrfToken?: string }; recovery_codes?: string[] } | undefined;
      if (!payload) throw problem;
      if (payload.status?.totp_enabled !== true || !payload.recovery_codes?.length) throw new Error(t("settings.account.mfa.enableError"));
      adopt(payload, t("settings.account.mfa.enableError"));
      codes.set(payload.recovery_codes);
      saved.set(false);
      setup.set(null);
      await load();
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
      saved.set(false);
      reset();
      await load();
    }, t("settings.account.mfa.regenerateError"));

  const back = <Button variant="ghost" label={t("auth.mfa.backToSettings")} onPress={() => props.navigate("/settings/account")} />;
  const passwordField = <Field label={t("settings.account.mfa.currentPassword")} masked autoComplete="current-password" value={password()} onChange={password.set} />;
  const factorFields = (
    <View class="gap-3">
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
      <Field label={t("auth.mfa.existingFactorCode")} autoComplete="one-time-code" value={factorCode()} onChange={factorCode.set} />
    </View>
  );
  const form = (title: string, description: string, body: unknown, submit: { label: string; danger?: boolean; ready: boolean; onPress: () => void }) => (
    <View class="gap-4">
      <View class="gap-1">
        <Heading level={1}>{title}</Heading>
        <Text class="text-sm text-fg-muted">{description}</Text>
      </View>
      {error() ? <Alert tone="danger">{error()}</Alert> : null}
      {body as never}
      <View class="flex-row gap-2">
        <Button variant={submit.danger ? "danger" : "primary"} label={submit.label} disabled={busy() || !submit.ready} onPress={submit.onPress} />
        <Button variant="ghost" label={t("common.cancel")} disabled={busy()} onPress={reset} />
      </View>
    </View>
  );

  return (
    <View class="w-full max-w-md gap-4 self-center py-8">
      {status() === null ? (
        <Spinner label={t("common.loading")} />
      ) : codes().length > 0 ? (
        <View class="gap-4">
          <View class="gap-1">
            <Heading level={1}>{t("settings.account.mfa.recoveryCodesTitle")}</Heading>
            <Text class="text-sm text-fg-muted">{t("auth.mfa.recoverySubtitle")}</Text>
          </View>
          <View testID="recovery-codes" selectable class="flex-row flex-wrap gap-2 rounded-md bg-bg-sunken p-3">
            {codes().map((value) => <Text class="w-40 font-mono text-sm text-fg">{value}</Text>)}
          </View>
          <Checkbox label={t("auth.register.recoverySavedConfirm")} checked={saved()} onChange={saved.set} />
          <Button variant="primary" label={t("common.done")} disabled={!saved()} onPress={() => props.navigate("/settings/account")} />
        </View>
      ) : setup() ? (
        <View class="gap-4">
          <View class="gap-1">
            <Heading level={1}>{t("auth.mfa.setupTitle")}</Heading>
            <Text class="text-sm text-fg-muted">{t("auth.mfa.setupSubtitle")}</Text>
          </View>
          {error() ? <Alert tone="danger">{error()}</Alert> : null}
          {/* A named image (nsh's Image takes no image role; as RouteStrip). */}
          <View role="image" accessibilityLabel={t("auth.mfa.qrAlt")} style={{ width: 176, height: 176 }}>
            <Image src={qrSource(setup()!.otpauth_uri)} style={{ width: 176, height: 176 }} />
          </View>
          <Button variant="ghost" size="sm" label={showKey() ? t("auth.bootstrap.totp.setup.hideKey") : t("auth.bootstrap.totp.setup.showKey")} onPress={() => showKey.set(!showKey())} />
          {showKey() ? (
            <View selectable>
              <Text class="font-mono text-sm text-fg">{setup()!.secret}</Text>
            </View>
          ) : null}
          <Field label={t("auth.bootstrap.totp.setup.enterCode")} value={code()} inputMode="numeric" maxLength={6} autoComplete="one-time-code" onChange={(v) => code.set(v.replace(/\D/g, "").slice(0, 6))} />
          <View class="flex-row gap-2">
            <Button variant="primary" label={t("auth.bootstrap.totp.setup.verifyButton")} disabled={busy() || code().length < 6} onPress={() => void enable()} />
            <Button variant="ghost" label={t("common.cancel")} disabled={busy()} onPress={() => setup.set(null)} />
          </View>
        </View>
      ) : action() === "setup" ? (
        form(t("auth.mfa.confirmSetup"), t("auth.mfa.confirmSetupSubtitle"), passwordField, { label: t("auth.mfa.continueSetup"), ready: password().length > 0, onPress: () => void begin() })
      ) : action() === "disable" ? (
        form(t("settings.account.mfa.confirmDisable"), t("auth.mfa.disableSubtitle"), <View class="gap-3">{passwordField}{factorFields}</View>, {
          label: t("settings.account.mfa.confirmDisable"),
          danger: true,
          ready: password().length > 0 && factorCode().trim().length > 0,
          onPress: () => void disable(),
        })
      ) : action() === "regenerate" ? (
        form(t("settings.account.mfa.regenerateTitle"), t("auth.mfa.regenerateSubtitle"), <View class="gap-3">{passwordField}{factorFields}</View>, {
          label: t("settings.account.mfa.confirmRegenerate"),
          ready: password().length > 0 && factorCode().trim().length > 0,
          onPress: () => void regenerate(),
        })
      ) : status()!.totp_enabled ? (
        <View class="gap-4">
          <View class="gap-1">
            <Heading level={1}>{t("auth.mfa.enabledTitle")}</Heading>
            <Text class="text-sm text-fg-muted">{tn("settings.account.mfa.remainingCodes", status()!.recovery_codes_remaining)}</Text>
          </View>
          <View class="flex-row flex-wrap gap-2">
            <Button label={t("settings.account.mfa.regenerateButton")} onPress={() => action.set("regenerate")} />
            <Button variant="danger" label={t("settings.account.mfa.disableButton")} onPress={() => action.set("disable")} />
            {back}
          </View>
        </View>
      ) : (
        <View class="gap-4">
          <View class="gap-1">
            <Heading level={1}>{t("auth.mfa.introTitle")}</Heading>
            <Text class="text-sm text-fg-muted">{t("auth.mfa.introSubtitle")}</Text>
          </View>
          <View class="flex-row flex-wrap gap-2">
            <Button variant="primary" label={t("settings.account.mfa.beginSetup")} onPress={() => action.set("setup")} />
            {back}
          </View>
        </View>
      )}
    </View>
  );
}
