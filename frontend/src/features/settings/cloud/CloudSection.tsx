// web/'s Cloud import settings: the saved cloud credentials with their state
// (Reconnect, Disconnect, Remove), and Add credential: choose a provider,
// enter the fields it describes, and answer its verification challenge. A
// reconnect that needs verification opens on the challenge. Provider words
// are keys the Server sends (tServer).
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import type { components } from "lumilio-api";
import { Alert, Badge, Button, Field, Heading, Spinner } from "lumilio-ui";
import { ConfirmDialog, Dialog } from "lumilio-ui/overlays";
import { Select } from "lumilio-ui/controls";
import { tServer } from "../../../lib/i18n";
import { localizeAPIProblem } from "../../../lib/problem";
import { api } from "../../../lib/session";
import { toast } from "../../../lib/toast";

type Schemas = components["schemas"];
type Credential = Schemas["CloudCredentialDTO"];
type Provider = Schemas["CloudProviderDTO"];
type Challenge = Schemas["CloudAuthChallengeDTO"];
type ProviderField = Schemas["CloudProviderFieldDTO"];
type Values = Record<string, string>;

// web/'s cloudCredentialForm.ts.
const initialValues = (fields: ProviderField[] = []) =>
  fields.reduce<Values>((values, field) => (field.name ? { ...values, [field.name]: field.type === "select" ? (field.options?.[0]?.value ?? "") : "" } : values), {});
const filled = (fields: ProviderField[] = [], values: Values) => fields.every((field) => !field.required || !field.name || values[field.name]?.trim());

function statusLabel(status?: string) {
  switch (status) {
    case "connected":
      return t("settings.cloud.status.connected");
    case "pending_challenge":
      return t("settings.cloud.status.pendingChallenge");
    case "error":
      return t("settings.cloud.status.error");
    case "disabled":
      return t("settings.cloud.status.disabled");
    default:
      return t("settings.cloud.status.unknown");
  }
}

function Fields(props: { fields: ProviderField[]; values: () => Values; onChange: (name: string, value: string) => void }) {
  return (
    <View class="gap-3">
      {props.fields
        .filter((field) => field.name)
        .map((field) => {
          const name = field.name!;
          const label = tServer(field.label);
          return field.type === "select" ? (
            <Select label={label} value={props.values()[name] ?? ""} onChange={(value) => props.onChange(name, value ?? "")} options={(field.options ?? []).map((option) => ({ value: option.value ?? "", title: tServer(option.label) || option.value || "" }))} />
          ) : (
            <Field
              label={label}
              hint={field.help_text ? tServer(field.help_text) : undefined}
              placeholder={tServer(field.placeholder) || undefined}
              masked={field.type === "password"}
              autoComplete={field.autocomplete as never}
              value={props.values()[name] ?? ""}
              onChange={(value) => props.onChange(name, value)}
            />
          );
        })}
    </View>
  );
}

export function CloudSection() {
  const credentials = signal<Credential[] | null>(null);
  const providers = signal<Provider[]>([]);
  const failure = signal("");
  const loadFailed = signal(false);
  const busy = signal(false);
  const confirming = signal<{ credential: Credential; action: "disconnect" | "remove" } | null>(null);
  // The add dialog: a provider, then its fields; or a challenge to answer.
  const adding = signal(false);
  const provider = signal<Provider | null>(null);
  const label = signal("");
  const values = signal<Values>({});
  const pending = signal<{ credential: Credential; challenge: Challenge } | null>(null);
  const answers = signal<Values>({});
  const dialogFailure = signal("");

  const load = () => {
    void api.GET("/api/v1/cloud/credentials", {}).then(
      ({ data }) => (data ? (credentials.set((data as { credentials?: Credential[] }).credentials ?? []), loadFailed.set(false)) : loadFailed.set(true)),
      () => loadFailed.set(true),
    );
    void api.GET("/api/v1/cloud/providers", {}).then(({ data }) => providers.set((data as { providers?: Provider[] } | undefined)?.providers ?? []), () => {});
  };
  load();

  function openAdd(resume: { credential: Credential; challenge: Challenge } | null) {
    failure.set("");
    dialogFailure.set("");
    provider.set(null);
    label.set("");
    values.set({});
    pending.set(resume);
    answers.set(initialValues(resume?.challenge.fields));
    adding.set(true);
  }
  async function attempt(action: () => Promise<void>, fallback: string, show: (message: string) => void) {
    busy.set(true);
    try {
      await action();
    } catch (error) {
      show(error instanceof Error && !("type" in error) ? error.message : localizeAPIProblem(error, fallback));
    } finally {
      busy.set(false);
    }
  }
  const create = () =>
    attempt(async () => {
      const { data, error, response } = await api.POST("/api/v1/cloud/credentials", { body: { display_name: label().trim() || undefined, provider: provider()!.id, inputs: values() } as never });
      if (!response.ok) throw error;
      const result = data as unknown as { credential?: Credential; auth_status?: string; challenge?: Challenge };
      if (!result.credential) throw new Error(t("settings.cloud.errors.emptyCredentialResponse"));
      load();
      if (result.auth_status === "challenge_required" && result.challenge) {
        pending.set({ credential: result.credential, challenge: result.challenge });
        answers.set(initialValues(result.challenge.fields));
      } else {
        adding.set(false);
        toast(t("settings.cloud.messages.connected"), { tone: "success" });
      }
    }, t("settings.cloud.errors.createFailed"), dialogFailure.set);
  const verify = () =>
    attempt(async () => {
      const { error, response } = await api.POST("/api/v1/cloud/credentials/{id}/auth-challenge", { params: { path: { id: pending()!.credential.id ?? "" } }, body: { inputs: answers() } } as never);
      if (!response.ok) throw error;
      adding.set(false);
      toast(t("settings.cloud.messages.verified"), { tone: "success" });
      load();
    }, t("settings.cloud.errors.verifyFailed"), dialogFailure.set);
  const reconnect = (credential: Credential) =>
    attempt(async () => {
      failure.set("");
      const { data, error, response } = await api.POST("/api/v1/cloud/credentials/{id}/reconnect", { params: { path: { id: credential.id ?? "" } }, body: { inputs: {} } } as never);
      if (!response.ok) throw error;
      const result = data as unknown as { auth_status?: string; challenge?: Challenge; credential?: Credential };
      if (result.auth_status === "connected") toast(t("settings.cloud.messages.reconnected"), { tone: "success" });
      else if (result.auth_status === "password_required") failure.set(t("settings.cloud.errors.sessionExpired"));
      else if (result.auth_status === "challenge_required" && result.challenge && result.credential) openAdd({ credential: result.credential, challenge: result.challenge });
      load();
    }, t("settings.cloud.errors.reconnectFailed"), failure.set);
  const confirmed = () => {
    const { credential, action } = confirming()!;
    void attempt(async () => {
      failure.set("");
      const { error, response } =
        action === "disconnect"
          ? await api.POST("/api/v1/cloud/credentials/{id}/disconnect", { params: { path: { id: credential.id ?? "" } } } as never)
          : await api.DELETE("/api/v1/cloud/credentials/{id}", { params: { path: { id: credential.id ?? "" } } } as never);
      if (!response.ok) throw error;
      toast(action === "disconnect" ? t("settings.cloud.messages.disconnected") : t("settings.cloud.messages.removed"), { tone: "success" });
      load();
    }, action === "disconnect" ? t("settings.cloud.errors.disconnectFailed") : t("settings.cloud.errors.removeFailed"), failure.set);
  };

  const state = (credential: Credential) =>
    credential.status === "connected" || credential.status === "pending_challenge" || credential.status === "error" ? (
      <Badge tone={credential.status === "connected" ? "neutral" : credential.status === "error" ? "danger" : "warning"}>{statusLabel(credential.status)}</Badge>
    ) : (
      <Text class="text-xs text-fg-muted">{statusLabel(credential.status)}</Text>
    );

  return (
    <View class="gap-6">
      <View class="flex-row items-center gap-2">
        <View class="flex-1">
          <Heading level={1}>{t("settings.nav.cloudImport")}</Heading>
        </View>
        <Button size="sm" variant="primary" leadingIcon="lucide/plus" label={t("settings.cloud.addCredential")} disabled={providers().length === 0} onPress={() => openAdd(null)} />
      </View>
      <View class="gap-2">
        <Heading level={2}>{t("settings.cloud.savedTitle")}</Heading>
        {failure() && !confirming() ? <Alert tone="danger">{failure()}</Alert> : null}
        {loadFailed() ? (
          <Alert tone="warning">{t("settings.cloud.loadError")}</Alert>
        ) : credentials() === null ? (
          <Spinner label={t("common.loading")} />
        ) : credentials()!.length === 0 ? (
          <Text class="text-sm text-fg-muted">{t("settings.cloud.empty")}</Text>
        ) : (
          <View web={{ element: "ul" }} accessibilityLabel={t("settings.cloud.savedTitle")} class="overflow-hidden rounded-lg border border-border">
            {credentials()!.map((credential) => (
              <View web={{ element: "li" }} class="flex-row items-center gap-3 border-b border-border px-3.5 py-2.5">
                <View class="min-w-0 flex-1">
                  <Text class="text-sm font-medium text-fg">{credential.display_name ?? ""}</Text>
                  <Text class="text-xs text-fg-muted">{tServer(credential.provider_title) || credential.provider || ""}</Text>
                  {credential.masked_identity ? <Text class="font-mono text-xs text-fg-subtle">{credential.masked_identity}</Text> : null}
                </View>
                {state(credential)}
                {credential.status === "disabled" || credential.status === "error" ? (
                  <Button size="sm" label={t("settings.cloud.reconnect")} disabled={busy() || !credential.id} onPress={() => void reconnect(credential)} />
                ) : credential.status === "connected" ? (
                  <Button size="sm" label={t("settings.cloud.disconnect")} disabled={busy() || !credential.id} onPress={() => confirming.set({ credential, action: "disconnect" })} />
                ) : null}
                <Button size="sm" variant="ghost" label={t("settings.cloud.remove")} disabled={busy() || !credential.id} onPress={() => confirming.set({ credential, action: "remove" })} />
              </View>
            ))}
          </View>
        )}
      </View>
      <ConfirmDialog
        open={confirming() !== null}
        title={confirming()?.action === "remove" ? t("settings.cloud.removeTitle", { name: confirming()?.credential.display_name ?? "" }) : t("settings.cloud.disconnectTitle", { name: confirming()?.credential.display_name ?? "" })}
        description={confirming()?.action === "remove" ? t("settings.cloud.removeConfirm", { name: confirming()?.credential.display_name ?? "" }) : t("settings.cloud.disconnectConfirm", { name: confirming()?.credential.display_name ?? "" })}
        confirmLabel={confirming()?.action === "remove" ? t("settings.cloud.remove") : t("settings.cloud.disconnect")}
        cancelLabel={t("common.cancel")}
        destructive
        onConfirm={confirmed}
        onClose={() => confirming.set(null)}
      />
      {pending() ? (
        <Dialog
          open={adding()}
          onClose={() => adding.set(false)}
          title={tServer(pending()!.challenge.title) || t("settings.cloud.verifyTitle")}
          description={tServer(pending()!.challenge.description, (pending()!.challenge.params ?? {}) as Record<string, string>) || t("settings.cloud.verifyDescription", { name: pending()!.credential.display_name ?? "" })}
          footer={[<Button label={t("settings.cloud.verify")} variant="primary" disabled={busy() || !filled(pending()!.challenge.fields, answers())} onPress={() => void verify()} />]}
        >
          {dialogFailure() ? <Alert tone="danger">{dialogFailure()}</Alert> : null}
          <Fields fields={pending()!.challenge.fields ?? []} values={answers} onChange={(name, value) => answers.set({ ...answers(), [name]: value })} />
        </Dialog>
      ) : provider() ? (
        <Dialog
          open={adding()}
          onClose={() => adding.set(false)}
          title={t("settings.cloud.providerFormTitle", { provider: tServer(provider()!.title) })}
          description={tServer(provider()!.security_note) || t("settings.cloud.providerFormDescription")}
          footer={[
            <Button label={t("common.back")} variant="ghost" disabled={busy()} onPress={() => provider.set(null)} />,
            <Button label={t("settings.cloud.connectCredential")} variant="primary" disabled={busy() || !filled(provider()!.form_fields, values())} onPress={() => void create()} />,
          ]}
        >
          {dialogFailure() ? <Alert tone="danger">{dialogFailure()}</Alert> : null}
          <Field label={t("settings.cloud.fields.label")} placeholder={t("settings.cloud.placeholders.label")} value={label()} onChange={label.set} />
          <Fields fields={provider()!.form_fields ?? []} values={values} onChange={(name, value) => values.set({ ...values(), [name]: value })} />
        </Dialog>
      ) : (
        <Dialog open={adding()} onClose={() => adding.set(false)} title={t("settings.cloud.providerTitle")}>
          {providers().map((choice) => (
            <View class="flex-row items-center gap-3 border-t border-border py-2.5">
              <View class="min-w-0 flex-1">
                <Text class="text-sm font-medium text-fg">{tServer(choice.title)}</Text>
                <Text class="text-xs text-fg-muted">{tServer(choice.description)}</Text>
              </View>
              <Button
                size="sm"
                label={t("common.select")}
                disabled={choice.status !== "enabled"}
                onPress={() => {
                  provider.set(choice);
                  values.set(initialValues(choice.form_fields));
                }}
              />
            </View>
          ))}
        </Dialog>
      )}
    </View>
  );
}
