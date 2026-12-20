// Settings, Cloud import (mirrors web/src/features/settings/flows/cloud/): a
// LedgerPage whose header adds a credential, and one Group of saved
// credentials, each a Row with its state Badge, one action (Reconnect or
// Disconnect) and Remove in its overflow menu; and Add credential: choose a provider,
// enter the fields it describes, and answer its verification challenge. A
// reconnect that needs verification opens on the challenge. Provider words
// are keys the Server sends (tServer).
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import type { components } from "lumilio-api";
import { Alert, Badge, Button, Field, type FieldProps, PasswordInput, Skeleton } from "lumilio-ui";
import { LedgerPage, PageHeader, Section } from "../../../components/page";
import { Group, Row } from "../../../components/ledger";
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

const AUTO_COMPLETE: readonly NonNullable<FieldProps["autoComplete"]>[] = ["username", "current-password", "new-password", "one-time-code", "email", "off"];
const toAutoComplete = (value?: string): FieldProps["autoComplete"] => (value && (AUTO_COMPLETE as readonly string[]).includes(value) ? (value as FieldProps["autoComplete"]) : undefined);

/**
 * web/'s CredentialFields: the provider-described inputs of a credential or of
 * its verification challenge, each a Field with its label, hint and required
 * mark; a password with its reveal toggle; a choice as a Select under the same
 * label lumilio-ui's Field draws.
 */
function Fields(props: { fields: ProviderField[]; values: () => Values; onChange: (name: string, value: string) => void; disabled: boolean }) {
  return (
    <Each of={props.fields.filter((field) => field.name)} key={(field) => field.name!}>
      {(field) => {
        const name = () => field().name!;
        const label = () => tServer(field().label);
        const hint = () => (field().help_text ? tServer(field().help_text) : undefined);
        const placeholder = () => tServer(field().placeholder) || undefined;
        return (
          <If
            when={field().type === "select"}
            else={
              <If
                when={field().type === "password"}
                else={
                  <Field
                    label={label()}
                    hint={hint()}
                    required={field().required}
                    disabled={props.disabled}
                    placeholder={placeholder()}
                    autoComplete={toAutoComplete(field().autocomplete)}
                    value={props.values()[name()] ?? ""}
                    onChange={(value) => props.onChange(name(), value)}
                  />
                }
              >
                <PasswordInput
                  label={label()}
                  hint={hint()}
                  required={field().required}
                  disabled={props.disabled}
                  placeholder={placeholder()}
                  showPasswordLabel={t("ui.showPassword")}
                  hidePasswordLabel={t("ui.hidePassword")}
                  autoComplete={toAutoComplete(field().autocomplete)}
                  value={props.values()[name()] ?? ""}
                  onChange={(value) => props.onChange(name(), value)}
                />
              </If>
            }
          >
            <View class="gap-1.5">
              <View class="flex-row items-center gap-1">
                <Text accessibilityElementsHidden class="text-xs font-medium text-fg-muted">
                  {label()}
                </Text>
                <If when={field().required}>
                  <Text accessibilityElementsHidden class="text-xs font-medium text-danger">
                    *
                  </Text>
                </If>
              </View>
              <Select
                label={label()}
                disabled={props.disabled}
                value={props.values()[name()] ?? ""}
                onChange={(value) => props.onChange(name(), value ?? "")}
                options={(field().options ?? []).map((option) => ({ value: option.value ?? "", title: tServer(option.label) || option.value || "" }))}
              />
              <If when={hint()}>
                <Text class="text-xs text-fg-muted">{hint() ?? ""}</Text>
              </If>
            </View>
          </If>
        );
      }}
    </Each>
  );
}

export function CloudSection() {
  const credentials = signal<Credential[] | null>(null);
  const providers = signal<Provider[]>([]);
  const providersFailed = signal(false);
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

  const loadProviders = () =>
    void api.GET("/api/v1/cloud/providers", {}).then(
      ({ data }) => (data ? (providers.set((data as { providers?: Provider[] }).providers ?? []), providersFailed.set(false)) : providersFailed.set(true)),
      () => providersFailed.set(true),
    );
  const load = () => {
    void api.GET("/api/v1/cloud/credentials", {}).then(
      ({ data }) => (data ? (credentials.set((data as { credentials?: Credential[] }).credentials ?? []), loadFailed.set(false)) : loadFailed.set(true)),
      () => loadFailed.set(true),
    );
    loadProviders();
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
  const closeAdd = () => {
    if (!busy()) adding.set(false);
  };
  async function attempt(action: () => Promise<void>, fallback: string, show: (message: string) => void) {
    busy.set(true);
    try {
      await action();
    } catch (error) {
      show(error instanceof Error && !("type" in error) ? error.message : localizeAPIProblem(error, fallback));
      throw error;
    } finally {
      busy.set(false);
    }
  }
  const create = () =>
    attempt(
      async () => {
        dialogFailure.set("");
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
      },
      t("settings.cloud.errors.createFailed"),
      dialogFailure.set,
    ).catch(() => null);
  const verify = () =>
    attempt(
      async () => {
        dialogFailure.set("");
        const { error, response } = await api.POST("/api/v1/cloud/credentials/{id}/auth-challenge", { params: { path: { id: pending()!.credential.id ?? "" } }, body: { inputs: answers() } } as never);
        if (!response.ok) throw error;
        adding.set(false);
        toast(t("settings.cloud.messages.verified"), { tone: "success" });
        load();
      },
      t("settings.cloud.errors.verifyFailed"),
      dialogFailure.set,
    ).catch(() => null);
  const reconnect = (credential: Credential) =>
    attempt(
      async () => {
        failure.set("");
        const { data, error, response } = await api.POST("/api/v1/cloud/credentials/{id}/reconnect", { params: { path: { id: credential.id ?? "" } }, body: { inputs: {} } } as never);
        if (!response.ok) throw error;
        const result = data as unknown as { auth_status?: string; challenge?: Challenge; credential?: Credential };
        if (result.auth_status === "connected") toast(t("settings.cloud.messages.reconnected"), { tone: "success" });
        else if (result.auth_status === "password_required") failure.set(t("settings.cloud.errors.sessionExpired"));
        else if (result.auth_status === "challenge_required" && result.challenge && result.credential) openAdd({ credential: result.credential, challenge: result.challenge });
        load();
      },
      t("settings.cloud.errors.reconnectFailed"),
      failure.set,
    ).catch(() => null);
  // web/'s confirm: it waits on the change and, when it fails, keeps the
  // dialog open with the Problem inside it (ConfirmDialog stays open on a rejection).
  const confirmed = () => {
    const { credential, action } = confirming()!;
    failure.set("");
    return attempt(
      async () => {
        const { error, response } =
          action === "disconnect"
            ? await api.POST("/api/v1/cloud/credentials/{id}/disconnect", { params: { path: { id: credential.id ?? "" } } } as never)
            : await api.DELETE("/api/v1/cloud/credentials/{id}", { params: { path: { id: credential.id ?? "" } } } as never);
        if (!response.ok) throw error;
        toast(action === "disconnect" ? t("settings.cloud.messages.disconnected") : t("settings.cloud.messages.removed"), { tone: "success" });
        load();
      },
      action === "disconnect" ? t("settings.cloud.errors.disconnectFailed") : t("settings.cloud.errors.removeFailed"),
      failure.set,
    );
  };

  const state = (credential: Credential) => {
    const label = statusLabel(credential.status);
    switch (credential.status) {
      case "connected":
        return (
          <Badge variant="plain" icon="lucide/check">
            {label}
          </Badge>
        );
      case "pending_challenge":
        return (
          <Badge variant="plain" tone="warning" icon="lucide/triangle-alert">
            {label}
          </Badge>
        );
      case "error":
        return (
          <Badge variant="plain" tone="danger" icon="lucide/triangle-alert">
            {label}
          </Badge>
        );
      default:
        return <Text class="text-xs text-fg-muted">{label}</Text>;
    }
  };
  const action = (credential: Credential) =>
    credential.status === "disabled" || credential.status === "error" ? (
      <Button size="sm" label={t("settings.cloud.reconnect")} pending={busy()} disabled={!credential.id} onPress={() => void reconnect(credential)} />
    ) : credential.status === "connected" ? (
      <Button size="sm" label={t("settings.cloud.disconnect")} disabled={!credential.id} onPress={() => confirming.set({ credential, action: "disconnect" })} />
    ) : null;
  const confirmingName = () => confirming()?.credential.display_name ?? "";
  const cancel = () => <Button label={t("common.cancel")} disabled={busy()} onPress={closeAdd} />;

  return (
    <LedgerPage
      header={
        <PageHeader
          title={t("settings.nav.cloudImport")}
          actions={<Button variant="primary" leadingIcon="lucide/plus" label={t("settings.cloud.addCredential")} disabled={providers().length === 0} onPress={() => openAdd(null)} />}
        />
      }
    >
      <Section label={t("settings.cloud.savedTitle")}>
        <If when={failure() && !confirming()}>
          <Alert tone="danger">{failure()}</Alert>
        </If>
        <If
          when={!loadFailed()}
          else={
            <Alert tone="warning" action={<Button size="sm" label={t("common.retry")} onPress={load} />}>
              {t("settings.cloud.loadError")}
            </Alert>
          }
        >
          <If
            when={credentials()}
            else={
              <View accessibilityState={{ busy: true }} class="gap-2">
                <Skeleton height={44} />
                <Skeleton height={44} />
              </View>
            }
          >
            {(list) => (
              <If when={list().length > 0} else={<Text class="text-sm text-fg-muted">{t("settings.cloud.empty")}</Text>}>
                <Group label={t("settings.cloud.savedTitle")}>
                  <Each of={list()} key={(credential) => credential.id ?? credential.display_name ?? ""}>
                    {(credential) => (
                      <Row
                        icon="cloud-import"
                        name={credential().display_name ?? ""}
                        description={tServer(credential().provider_title) || credential().provider || undefined}
                        mono={credential().masked_identity || undefined}
                        state={state(credential())}
                        action={action(credential())}
                        menu={[{ id: "remove", label: t("settings.cloud.remove"), destructive: true, disabled: !credential().id }]}
                        onMenuSelect={() => confirming.set({ credential: credential(), action: "remove" })}
                      />
                    )}
                  </Each>
                </Group>
              </If>
            )}
          </If>
        </If>
      </Section>
      <ConfirmDialog
        open={confirming() !== null}
        title={confirming()?.action === "remove" ? t("settings.cloud.removeTitle", { name: confirmingName() }) : t("settings.cloud.disconnectTitle", { name: confirmingName() })}
        description={confirming()?.action === "remove" ? t("settings.cloud.removeBody") : t("settings.cloud.disconnectBody")}
        confirmLabel={confirming()?.action === "remove" ? t("settings.cloud.removeConfirm", { name: confirmingName() }) : t("settings.cloud.disconnectConfirm", { name: confirmingName() })}
        cancelLabel={t("common.cancel")}
        destructive={confirming()?.action === "remove"}
        error={confirming() && failure() ? failure() : undefined}
        onConfirm={confirmed}
        onClose={() => confirming.set(null)}
      />
      {/* web/'s AddCredentialDialog: the challenge, the provider's form, or the choice of provider. */}
      <If
        when={pending()}
        else={
          <If
            when={provider()}
            else={
              <Dialog open={adding()} onClose={closeAdd} closeLabel={t("common.close")} title={t("settings.cloud.providerTitle")} footer={cancel()}>
                <If
                  when={!providersFailed()}
                  else={
                    <Alert tone="warning" action={<Button size="sm" label={t("common.retry")} onPress={loadProviders} />}>
                      {t("settings.cloud.providersError")}
                    </Alert>
                  }
                >
                  <Group>
                    <Each of={providers()} key={(choice) => choice.id ?? choice.title ?? ""}>
                      {(choice) => (
                        <Row
                          icon="cloud-import"
                          name={tServer(choice().title)}
                          description={tServer(choice().description) || undefined}
                          action={
                            <Button
                              size="sm"
                              label={t("common.select")}
                              disabled={choice().status !== "enabled"}
                              onPress={() => {
                                if (!choice().id) return;
                                provider.set(choice());
                                values.set(initialValues(choice().form_fields));
                              }}
                            />
                          }
                        />
                      )}
                    </Each>
                  </Group>
                </If>
              </Dialog>
            }
          >
            {(chosen) => (
              <Dialog
                open={adding()}
                onClose={closeAdd}
                dismissible={!busy()}
                closeLabel={t("common.close")}
                title={t("settings.cloud.providerFormTitle", { provider: tServer(chosen().title) })}
                description={tServer(chosen().security_note) || t("settings.cloud.providerFormDescription")}
                error={dialogFailure() || undefined}
                secondaryAction={<Button label={t("common.back")} disabled={busy()} onPress={() => provider.set(null)} />}
                footer={
                  <>
                    {cancel()}
                    <Button label={t("settings.cloud.connectCredential")} variant="primary" pending={busy()} disabled={!filled(chosen().form_fields, values())} onPress={() => void create()} />
                  </>
                }
              >
                <View class="gap-4">
                  <Field label={t("settings.cloud.fields.label")} placeholder={t("settings.cloud.placeholders.label")} disabled={busy()} value={label()} onChange={label.set} />
                  <Fields fields={chosen().form_fields ?? []} values={values} disabled={busy()} onChange={(name, value) => values.set({ ...values(), [name]: value })} />
                </View>
              </Dialog>
            )}
          </If>
        }
      >
        {(resume) => (
          <Dialog
            open={adding()}
            onClose={closeAdd}
            dismissible={!busy()}
            closeLabel={t("common.close")}
            title={tServer(resume().challenge.title) || t("settings.cloud.verifyTitle")}
            description={
              tServer(resume().challenge.description, (resume().challenge.params ?? {}) as Record<string, string>) ||
              t("settings.cloud.verifyDescription", { name: resume().credential.display_name ?? "" })
            }
            error={dialogFailure() || undefined}
            footer={
              <>
                {cancel()}
                <Button label={t("settings.cloud.verify")} variant="primary" pending={busy()} disabled={!filled(resume().challenge.fields, answers())} onPress={() => void verify()} />
              </>
            }
          >
            <View class="gap-4">
              <Fields fields={resume().challenge.fields ?? []} values={answers} disabled={busy()} onChange={(name, value) => answers.set({ ...answers(), [name]: value })} />
            </View>
          </Dialog>
        )}
      </If>
    </LedgerPage>
  );
}
