// Settings, AI (mirrors web/src/features/settings/flows/ai/AISection.tsx): a
// LedgerPage with the Lumilio Agent section (what it can do, on or off, the
// provider, model, base URL and API key, checked against the provider before
// saving while the Agent is on) and the Lumen Intelligence section (what a
// Lumen node may read, one row per capability with its tier-one icon).
// Saved as one draft through the SaveBar, as web/'s useDraftSettings does.
import { computed, signal, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Field, Icon, IconButton, Skeleton, type IconName } from "lumilio-ui";
import { Select, Switch } from "lumilio-ui/controls";
import { LedgerPage, PageHeader, Section } from "../../../components/page";
import { Group, Row } from "../../../components/ledger";
import { localizeAPIProblem } from "../../../lib/problem";
import { api } from "../../../lib/session";
import { SaveBar, savedFlag } from "../SaveBar";
import { refreshAgentAvailability } from "../../agent";
import { buildPayload, buildValidationPayload, toServerDraft, type AISettingsDraft } from "./aiDraft";
import { findProviderDescriptor, normalizeProvider, normalizeProviderDescriptors, type AgentProvider, type LLMProviderDescriptor } from "./llmProviders";

type MLKey = keyof AISettingsDraft["ml"];
const ML_TASKS: { key: MLKey; name: "semantic" | "videoSemantic" | "bioclip" | "ocr" | "face"; icon: IconName }[] = [
  { key: "semanticEnabled", name: "semantic", icon: "semantic" },
  { key: "videoSemanticEnabled", name: "videoSemantic", icon: "video" },
  { key: "bioclipEnabled", name: "bioclip", icon: "species" },
  { key: "ocrEnabled", name: "ocr", icon: "ocr" },
  { key: "faceEnabled", name: "face", icon: "person" },
];

export function AISection() {
  const draft = signal<AISettingsDraft | null>(null);
  const server = signal("");
  const providers = signal<LLMProviderDescriptor[]>([]);
  const storedProvider = signal<AgentProvider>("none");
  const keyStored = signal(false);
  const loadFailed = signal(false);
  const saving = signal(false);
  const validating = signal(false);
  const justSaved = savedFlag();
  const keyShown = signal(false);
  const saveError = signal<unknown>(null);
  const validation = signal<{ tone: "success" | "danger"; message: string } | null>(null);
  const load = () =>
    void api.GET("/api/v1/settings/system", {}).then(
      ({ data }) => {
        if (!data) return loadFailed.set(true);
        const next = toServerDraft(data as never)!;
        draft.set(next);
        server.set(JSON.stringify(next));
        const llm = (data as unknown as { llm?: { supported_providers?: never; provider?: string; api_key_configured?: boolean } }).llm;
        providers.set(normalizeProviderDescriptors(llm?.supported_providers));
        storedProvider.set(normalizeProvider(llm?.provider));
        keyStored.set(Boolean(llm?.api_key_configured));
        loadFailed.set(false);
      },
      () => loadFailed.set(true),
    );
  load();
  const dirty = computed(() => draft() !== null && JSON.stringify(draft()) !== server());
  const busy = () => saving() || validating();
  const descriptor = () => (draft() ? findProviderDescriptor(providers(), draft()!.llm.provider) : undefined);
  const edit = (change: (current: AISettingsDraft) => AISettingsDraft) => {
    validation.set(null);
    justSaved.clear();
    draft.set(change(draft()!));
  };
  async function checkProvider() {
    const { error, response } = await api.POST("/api/v1/settings/system/validate-llm", { body: buildValidationPayload(draft()!, keyStored(), storedProvider(), providers()) as never });
    if (!response.ok) throw error;
  }
  async function validate() {
    validation.set(null);
    validating.set(true);
    try {
      await checkProvider();
      validation.set({ tone: "success", message: t("settings.aiSettings.validationSuccess") });
    } catch (error) {
      validation.set({ tone: "danger", message: localizeAPIProblem(error, t("settings.aiSettings.validationError")) });
    } finally {
      validating.set(false);
    }
  }
  async function save() {
    validation.set(null);
    saveError.set(null);
    saving.set(true);
    try {
      if (draft()!.llm.agentEnabled) await checkProvider();
      const { error, response } = await api.PATCH("/api/v1/settings/system", { body: buildPayload(draft()!) as never });
      if (!response.ok) throw error;
      // The draft is what the Server now holds; the reload confirms it.
      server.set(JSON.stringify(draft()));
      justSaved.flash();
      load();
      // web/ invalidates the capability query: the island and the panel learn at once.
      void refreshAgentAvailability();
    } catch (error) {
      saveError.set(error ?? new Error("save failed"));
    } finally {
      saving.set(false);
    }
  }
  // web/'s form: Return in a field of the Agent's validates the connection.
  const submit = () => {
    if (!saving() && !validating() && draft()?.llm.provider !== "none") void validate();
  };
  const header = <PageHeader title={t("settings.nav.ai")} />;
  return (
    <LedgerPage header={header}>
      <If
        when={!loadFailed()}
        else={
          <Alert tone="warning" action={<Button size="sm" label={t("common.retry")} onPress={load} />}>
            {t("settings.aiSettings.loadError")}
          </Alert>
        }
      >
        <If
          when={draft()}
          else={
            <View accessibilityState={{ busy: true }} class="gap-2">
              <Skeleton height={44} />
              <Skeleton height={44} />
              <Skeleton height={44} />
            </View>
          }
        >
          {(current) => (
            <>
              <Section label={t("settings.aiSettings.agentTitle")} description={t("settings.aiSettings.agentDescription")}>
                <View class="gap-3">
                  <Group>
                    <Row icon="ai" name={t("settings.aiSettings.capabilityTitle")} description={t("settings.aiSettings.capabilityDescription")} />
                    <Row
                      name={t("settings.aiSettings.agentEnabledLabel")}
                      action={
                        <Switch
                          hideLabel
                          label={t("settings.aiSettings.agentEnabledLabel")}
                          checked={current().llm.agentEnabled}
                          disabled={current().llm.provider === "none"}
                          onChange={(agentEnabled) => edit((d) => ({ ...d, llm: { ...d.llm, agentEnabled } }))}
                        />
                      }
                    />
                    <Row
                      name={t("settings.aiSettings.provider")}
                      action={
                        <View class="w-44">
                          <Select
                            label={t("settings.aiSettings.provider")}
                            value={current().llm.provider}
                            onChange={(value) => {
                              const provider = normalizeProvider(value ?? undefined);
                              // A stored secret belongs to the previous provider; the
                              // Server clears it unless a replacement comes in the same save.
                              edit((d) => ({ ...d, llm: { ...d.llm, provider, agentEnabled: provider === "none" ? false : d.llm.agentEnabled, apiKey: "", clearStoredKey: false } }));
                            }}
                            options={[
                              { value: "none", title: t("settings.aiSettings.providerOptions.unset") },
                              // In the Server's order, as web/ lists them.
                              ...providers().map(({ id }) => ({ value: id, title: t(`settings.aiSettings.providerOptions.${id}`) })),
                            ]}
                          />
                        </View>
                      }
                    />
                    <Row
                      name={t("settings.aiSettings.modelName")}
                      action={
                        <View class="w-56">
                          <Field
                            size="sm"
                            hideLabel
                            label={t("settings.aiSettings.modelName")}
                            value={current().llm.modelName}
                            onChange={(modelName) => edit((d) => ({ ...d, llm: { ...d.llm, modelName } }))}
                            onSubmit={submit}
                          />
                        </View>
                      }
                    />
                    <Row
                      name={t("settings.aiSettings.baseUrl")}
                      description={descriptor()?.baseURLRequired ? t("settings.aiSettings.baseUrlRequiredDescription") : t("settings.aiSettings.baseUrlDescription")}
                      action={
                        <View class="w-56">
                          <Field
                            size="sm"
                            hideLabel
                            label={t("settings.aiSettings.baseUrl")}
                            autoComplete="off"
                            required={descriptor()?.baseURLRequired}
                            value={current().llm.baseURL}
                            onChange={(baseURL) => edit((d) => ({ ...d, llm: { ...d.llm, baseURL } }))}
                            onSubmit={submit}
                          />
                        </View>
                      }
                    />
                    <Row
                      name={t("settings.aiSettings.apiKey")}
                      description={keyStored() ? t("settings.aiSettings.apiKeyStored") : t("settings.aiSettings.apiKeyNotStored")}
                      action={
                        <View class="w-56">
                          {/* web/'s PasswordInput; lumilio-ui's does not take hideLabel, so its reveal toggle is drawn here. */}
                          <Field
                            size="sm"
                            hideLabel
                            masked={!keyShown()}
                            label={t("settings.aiSettings.apiKey")}
                            trailing={
                              <IconButton
                                size="sm"
                                tooltip={false}
                                disabled={current().llm.clearStoredKey}
                                label={keyShown() ? t("ui.hidePassword") : t("ui.showPassword")}
                                icon={<Icon name={keyShown() ? "lucide/eye-off" : "lucide/eye"} size={14} />}
                                onPress={() => keyShown.update((shown) => !shown)}
                              />
                            }
                            autoComplete="new-password"
                            placeholder={t("settings.aiSettings.apiKeyPlaceholder")}
                            disabled={current().llm.clearStoredKey}
                            value={current().llm.apiKey}
                            onChange={(apiKey) => edit((d) => ({ ...d, llm: { ...d.llm, apiKey } }))}
                            onSubmit={submit}
                          />
                        </View>
                      }
                    />
                    <Row
                      name={t("settings.aiSettings.clearStoredKey")}
                      action={
                        <Switch
                          hideLabel
                          label={t("settings.aiSettings.clearStoredKey")}
                          checked={current().llm.clearStoredKey}
                          onChange={(clearStoredKey) => edit((d) => ({ ...d, llm: { ...d.llm, clearStoredKey, apiKey: clearStoredKey ? "" : d.llm.apiKey } }))}
                        />
                      }
                    />
                  </Group>
                  <If when={validation()}>{(result) => <Alert tone={result().tone}>{result().message}</Alert>}</If>
                </View>
              </Section>
              <Section label={t("settings.aiSettings.mlTitle")} description={t("settings.aiSettings.mlDescription")}>
                <View class="gap-3">
                  <Group>
                    {/* Video semantic search reuses semantic search's model and space,
                        so it shows only while semantic search is on. */}
                    <Each of={ML_TASKS.filter(({ key }) => key !== "videoSemanticEnabled" || current().ml.semanticEnabled)} key={(task) => task.key}>
                      {(task) => (
                        <Row
                          icon={task().icon}
                          name={t(`settings.aiSettings.taskNames.${task().name}`)}
                          description={t(`settings.aiSettings.taskDescriptions.${task().name}`)}
                          action={
                            <Switch
                              hideLabel
                              label={t(`settings.aiSettings.taskNames.${task().name}`)}
                              checked={current().ml[task().key]}
                              onChange={(checked) =>
                                edit((d) => {
                                  const ml = { ...d.ml, [task().key]: checked };
                                  // Turning the parent off turns the hidden video toggle off too.
                                  if (task().key === "semanticEnabled" && !checked) ml.videoSemanticEnabled = false;
                                  return { ...d, ml };
                                })
                              }
                            />
                          }
                        />
                      )}
                    </Each>
                  </Group>
                  <SaveBar
                    dirty={dirty()}
                    saving={saving()}
                    saved={justSaved.saved()}
                    error={saveError()}
                    canSave={dirty() && !busy()}
                    onSave={() => void save()}
                    onReset={() => {
                      validation.set(null);
                      saveError.set(null);
                      justSaved.clear();
                      draft.set(JSON.parse(server()));
                    }}
                    extra={
                      <Button
                        variant="secondary"
                        label={t("settings.aiSettings.validate")}
                        pending={validating()}
                        disabled={saving() || current().llm.provider === "none"}
                        onPress={() => void validate()}
                      />
                    }
                  />
                </View>
              </Section>
            </>
          )}
        </If>
      </If>
    </LedgerPage>
  );
}
