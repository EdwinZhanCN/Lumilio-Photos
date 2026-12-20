// web/'s Passkeys dialog: the enrolled passkeys as a Group (created, last
// used, Remove) and Add Passkey. Both changes are confirmed with the password
// and a current authenticator or recovery code (purpose passkey_mutation), and
// adopt the replacement session. A passkey is added on top of TOTP, so Add
// waits for it; where this engine cannot offer passkeys, the dialog says why.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import type { components } from "lumilio-api";
import { Alert, Button, Field, PasswordInput } from "lumilio-ui";
import { SegmentedControl } from "lumilio-ui/controls";
import { Dialog } from "lumilio-ui/overlays";
import { formatRelativeTime, Group, Row, Timestamp, toDate } from "../../../components/ledger";
import { effectiveLanguage } from "../../../lib/preferences";
import { localizeAPIProblem } from "../../../lib/problem";
import { api, session } from "../../../lib/session";
import { createCredential } from "../../../platform/webauthn";

type Passkey = components["schemas"]["PasskeyCredentialSummaryDTO"];
type Method = "totp" | "recovery_code";
type Feedback = { tone: "success" | "danger"; message: string } | null;

/** "Created 3 days ago" (web/'s description: the label, then a Timestamp). */
const created = (value?: string) => {
  const date = toDate(value);
  return `${t("settings.account.mfa.passkeyCreated")} ${date ? formatRelativeTime(date, effectiveLanguage()) : "—"}`;
};

export function PasskeysDialog(props: {
  open: boolean;
  totpEnabled: boolean;
  /** Why this engine cannot offer passkeys (web/'s getPasskeySupportMessage); null when it can. */
  unsupported: string | null;
  onClose: () => void;
  onChanged: () => void;
}) {
  const passkeys = signal<Passkey[] | null>(null);
  const loadFailed = signal(false);
  const password = signal("");
  const code = signal("");
  const method = signal<Method>("totp");
  const feedback = signal<Feedback>(null);
  const adding = signal(false);
  const removing = signal(false);
  const load = () =>
    void api.GET("/api/v1/auth/mfa/passkeys", {}).then(
      ({ data }) => (data ? (passkeys.set((data as { credentials?: Passkey[] }).credentials ?? []), loadFailed.set(false)) : loadFailed.set(true)),
      () => loadFailed.set(true),
    );
  load();
  const retry = () => {
    loadFailed.set(false);
    load();
  };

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
  async function run(state: typeof adding, work: () => Promise<void>, success: string, fallback: string) {
    state.set(true);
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
      state.set(false);
    }
  }
  const add = () =>
    run(
      adding,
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
      removing,
      async () => {
        const token = await securityToken();
        const { data, error } = await api.DELETE("/api/v1/auth/mfa/passkeys/{id}", { params: { path: { id: passkey.passkey_id } }, body: { security_token: token } } as never);
        adopt(data, error);
      },
      t("settings.account.passkeys.removed"),
      t("settings.account.passkeys.removeFailed"),
    );
  const busy = () => adding() || removing();
  const unavailable = () => props.unsupported ?? (!props.totpEnabled ? t("settings.account.mfa.passkeyRequiresTotp") : null);
  const ready = () => password().length > 0 && code().length > 0;
  const codeLabel = () => (method() === "totp" ? t("auth.mfa.totpCode") : t("auth.mfa.recoveryCode"));

  return (
    <Dialog
      open={props.open}
      onClose={props.onClose}
      dismissible={!busy()}
      closeLabel={t("common.close")}
      title={t("settings.account.mfa.enrolledPasskeys")}
      error={feedback()?.tone === "danger" ? feedback()?.message : undefined}
      footer={
        <>
          <Button label={t("common.close")} disabled={busy()} onPress={props.onClose} />
          <Button variant="primary" label={t("settings.account.mfa.addPasskey")} pending={adding()} disabled={busy() || Boolean(unavailable()) || !ready()} onPress={() => void add()} />
        </>
      }
    >
      <View class="gap-4">
        <If when={feedback()?.tone === "success"}>
          <Alert tone="success">{feedback()?.message ?? ""}</Alert>
        </If>
        <View class="gap-3">
          <View class="gap-0.5">
            <Text role="header" accessibilityLevel={3} class="text-sm font-medium text-fg">
              {t("settings.account.mfa.passkeySecurityTitle")}
            </Text>
            <Text class="text-xs text-fg-muted">{t("settings.account.mfa.passkeySecurityHint")}</Text>
          </View>
          <PasswordInput
            label={t("auth.login.password")}
            showPasswordLabel={t("ui.showPassword")}
            hidePasswordLabel={t("ui.hidePassword")}
            autoComplete="current-password"
            value={password()}
            onChange={password.set}
          />
          <SegmentedControl
            size="sm"
            label={t("settings.account.mfa.methodLabel")}
            value={method()}
            onChange={(value) => method.set(value === "recovery_code" ? "recovery_code" : "totp")}
            options={[
              { value: "totp", title: t("auth.mfa.totpCode") },
              { value: "recovery_code", title: t("auth.mfa.recoveryCode") },
            ]}
          />
          <Field label={codeLabel()} inputMode={method() === "totp" ? "numeric" : "text"} autoComplete="one-time-code" value={code()} onChange={code.set} />
        </View>
        <If when={unavailable()}>
          <Text class="text-xs text-fg-muted">{unavailable() ?? ""}</Text>
        </If>
        <If
          when={!loadFailed()}
          else={
            <Alert tone="warning" action={<Button size="sm" label={t("common.retry")} onPress={retry} />}>
              {t("settings.account.mfa.passkeyLoadError")}
            </Alert>
          }
        >
          <If when={passkeys()} else={<Text class="text-sm text-fg-muted">{t("common.loading")}</Text>}>
            {(list) => (
              <If when={list().length > 0} else={<Text class="text-sm text-fg-muted">{t("settings.account.mfa.noPasskeys")}</Text>}>
                <Group label={t("settings.account.mfa.enrolledPasskeys")}>
                  <Each of={list()} key={(passkey) => passkey.passkey_id ?? passkey.label}>
                    {(passkey) => (
                      <Row
                        name={passkey().label ?? ""}
                        description={created(passkey().created_at)}
                        state={
                          passkey().last_used_at ? (
                            <View class="flex-row items-baseline gap-1">
                              <Text class="text-xs text-fg-muted">{t("settings.account.mfa.passkeyLastUsed")}</Text>
                              <Timestamp size="caption" value={passkey().last_used_at} />
                            </View>
                          ) : null
                        }
                        action={
                          <Button
                            size="sm"
                            variant="ghost"
                            leadingIcon="lucide/trash-2"
                            label={t("common.remove")}
                            disabled={busy() || !passkey().passkey_id || !ready()}
                            onPress={() => void remove(passkey())}
                          />
                        }
                      />
                    )}
                  </Each>
                </Group>
              </If>
            )}
          </If>
        </If>
      </View>
    </Dialog>
  );
}
