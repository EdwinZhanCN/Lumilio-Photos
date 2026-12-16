// web/'s Passkeys dialog: the enrolled passkeys (created, last used, Remove)
// and Add Passkey. Both changes are confirmed with the password and a current
// authenticator or recovery code (purpose passkey_mutation), and adopt the
// replacement session. A passkey is added on top of TOTP, so Add waits for it;
// where this engine or the Server offers no passkeys, Add says why.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import type { components } from "lumilio-api";
import { Alert, Button, Field } from "lumilio-ui";
import { SegmentedControl } from "lumilio-ui/controls";
import { Dialog } from "lumilio-ui/overlays";
import { effectiveLanguage } from "../../../lib/preferences";
import { localizeAPIProblem } from "../../../lib/problem";
import { api, session } from "../../../lib/session";
import { createCredential } from "../../../platform/webauthn";
import { passkeySupported } from "../../auth/bootstrap/flow";

type Passkey = components["schemas"]["PasskeyCredentialSummaryDTO"];
type Method = "totp" | "recovery_code";
const date = (value?: string) => (value ? new Intl.DateTimeFormat(effectiveLanguage(), { dateStyle: "medium" }).format(new Date(value)) : "");

export function PasskeysDialog(props: { open: boolean; totpEnabled: boolean; onClose: () => void; onChanged: () => void }) {
  const passkeys = signal<Passkey[] | null>(null);
  const loadFailed = signal(false);
  const supported = signal(true);
  const password = signal("");
  const code = signal("");
  const method = signal<Method>("totp");
  const feedback = signal<{ tone: "success" | "danger"; message: string } | null>(null);
  const busy = signal(false);
  const load = () =>
    void api.GET("/api/v1/auth/mfa/passkeys", {}).then(
      ({ data }) => (data ? (passkeys.set((data as { credentials?: Passkey[] }).credentials ?? []), loadFailed.set(false)) : loadFailed.set(true)),
      () => loadFailed.set(true),
    );
  load();
  void passkeySupported().then(supported.set, () => supported.set(false));

  async function securityToken() {
    const { data, error } = await api.POST("/api/v1/auth/security/verify", { body: { current_password: password(), code: code(), method: method(), purpose: "passkey_mutation" } as never });
    const token = (data as { security_token?: string } | undefined)?.security_token;
    if (!token) throw error;
    return token;
  }
  const adopt = (data: unknown, problem: unknown) => {
    const next = (data as { session?: { token?: string; csrfToken?: string } } | undefined)?.session;
    if (!next) throw problem;
    session.adopt(next as never);
  };
  async function run(work: () => Promise<void>, success: string, fallback: string) {
    busy.set(true);
    feedback.set(null);
    try {
      await work();
      password.set("");
      code.set("");
      method.set("totp");
      feedback.set({ tone: "success", message: success });
      load();
      props.onChanged();
    } catch (error) {
      feedback.set({ tone: "danger", message: localizeAPIProblem(error, fallback) });
    } finally {
      busy.set(false);
    }
  }
  const add = () =>
    run(
      async () => {
        const token = await securityToken();
        const options = await api.POST("/api/v1/auth/mfa/passkeys/options", {});
        if (!options.data?.challenge_token) throw options.error;
        const raw = options.data.options as { publicKey?: Record<string, unknown> } & Record<string, unknown>;
        const credential = await createCredential(raw.publicKey ?? raw);
        const { data, error } = await api.POST("/api/v1/auth/mfa/passkeys/verify", { body: { challenge_token: options.data.challenge_token, credential, security_token: token } as never });
        adopt(data, error);
      },
      t("settings.account.passkeys.added"),
      t("settings.account.passkeys.addFailed"),
    );
  const remove = (passkey: Passkey) =>
    run(
      async () => {
        const token = await securityToken();
        const { data, error } = await api.DELETE("/api/v1/auth/mfa/passkeys/{id}", { params: { path: { id: passkey.passkey_id } }, body: { security_token: token } } as never);
        adopt(data, error);
      },
      t("settings.account.passkeys.removed"),
      t("settings.account.passkeys.removeFailed"),
    );
  const unavailable = () => (!supported() ? t("auth.passkeySupport.notSupported") : !props.totpEnabled ? t("settings.account.mfa.passkeyRequiresTotp") : "");
  const ready = () => password().length > 0 && code().trim().length > 0;

  return (
    <Dialog
      open={props.open}
      onClose={() => (busy() ? undefined : props.onClose())}
      title={t("settings.account.mfa.enrolledPasskeys")}
      footer={[
        <Button variant="ghost" label={t("common.close")} disabled={busy()} onPress={props.onClose} />,
        <Button variant="primary" label={t("settings.account.mfa.addPasskey")} disabled={busy() || unavailable() !== "" || !ready()} onPress={() => void add()} />,
      ]}
    >
      {feedback() ? <Alert tone={feedback()!.tone}>{feedback()!.message}</Alert> : null}
      <View class="gap-3">
        <View class="gap-0.5">
          <Text class="text-sm font-medium text-fg">{t("settings.account.mfa.passkeySecurityTitle")}</Text>
          <Text class="text-xs text-fg-muted">{t("settings.account.mfa.passkeySecurityHint")}</Text>
        </View>
        <Field label={t("auth.login.password")} masked autoComplete="current-password" value={password()} onChange={password.set} />
        <SegmentedControl
          label={t("settings.account.mfa.methodLabel")}
          value={method()}
          onChange={(value) => method.set(value === "recovery_code" ? "recovery_code" : "totp")}
          options={[
            { value: "totp", title: t("auth.mfa.totpCode") },
            { value: "recovery_code", title: t("auth.mfa.recoveryCode") },
          ]}
        />
        <Field label={method() === "totp" ? t("auth.mfa.totpCode") : t("auth.mfa.recoveryCode")} autoComplete="one-time-code" value={code()} onChange={code.set} />
      </View>
      {unavailable() ? <Text class="text-xs text-fg-muted">{unavailable()}</Text> : null}
      {loadFailed() ? (
        <Alert tone="warning">{t("settings.account.mfa.passkeyLoadError")}</Alert>
      ) : passkeys() === null ? (
        <Text class="text-sm text-fg-muted">{t("common.loading")}</Text>
      ) : passkeys()!.length === 0 ? (
        <Text class="text-sm text-fg-muted">{t("settings.account.mfa.noPasskeys")}</Text>
      ) : (
        <View web={{ element: "ul" }} accessibilityLabel={t("settings.account.mfa.enrolledPasskeys")} class="gap-0">
          {passkeys()!.map((passkey) => (
            <View web={{ element: "li" }} class="flex-row items-center gap-3 border-t border-border py-2">
              <View class="min-w-0 flex-1">
                <Text class="text-sm font-medium text-fg">{passkey.label}</Text>
                <Text class="text-xs text-fg-muted">{`${t("settings.account.mfa.passkeyCreated")} ${date(passkey.created_at)}`}</Text>
                {passkey.last_used_at ? <Text class="text-xs text-fg-muted">{`${t("settings.account.mfa.passkeyLastUsed")} ${date(passkey.last_used_at)}`}</Text> : null}
              </View>
              <Button size="sm" variant="ghost" label={t("common.remove")} disabled={busy() || !ready()} onPress={() => void remove(passkey)} />
            </View>
          ))}
        </View>
      )}
    </Dialog>
  );
}
