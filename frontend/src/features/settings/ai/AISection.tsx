// web/'s AI settings: the Lumilio Agent (on or off, the provider, model, base
// URL and API key, checked against the provider before saving while the Agent
// is on), and what a Lumen node may read. Saved as one draft, as web/'s
// useDraftSettings does.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Field, Heading, Spinner } from "lumilio-ui";
import { Select, Switch } from "lumilio-ui/controls";
import { localizeAPIProblem } from "../../../lib/problem";
import { api } from "../../../lib/session";
import { toast } from "../../../lib/toast";
import { buildPayload, buildValidationPayload, toServerDraft, type AISettingsDraft } from "./aiDraft";
import { findProviderDescriptor, LLM_PROVIDER_IDS, normalizeProvider, normalizeProviderDescriptors, type AgentProvider, type LLMProviderDescriptor } from "./llmProviders";

type MLKey = keyof AISettingsDraft["ml"];
const ML_TASKS: { key: MLKey; name: "semantic" | "videoSemantic" | "bioclip" | "ocr" | "face" }[] = [
  { key: "semanticEnabled", name: "semantic" },
  { key: "videoSemanticEnabled", name: "videoSemantic" },
  { key: "bioclipEnabled", name: "bioclip" },
  { key: "ocrEnabled", name: "ocr" },
  { key: "faceEnabled", name: "face" },
];

export function AISection() {
  const draft = signal<AISettingsDraft | null>(null);
  const server = signal("");
  const providers = signal<LLMProviderDescriptor[]>([]);
  const storedProvider = signal<AgentProvider>("none");
  const keyStored = signal(false);
  const failure = signal("");
  const busy = signal(false);
  const load = () =>
    void api.GET("/api/v1/settings/system", {}).then(({ data, error }) => {
      if (!data) return failure.set(localizeAPIProblem(error, t("settings.aiSettings.loadError")));
      const next = toServerDraft(data as never)!;
      draft.set(next);
      server.set(JSON.stringify(next));
      const llm = (data as unknown as { llm?: { supported_providers?: never; provider?: string; api_key_configured?: boolean } }).llm;
      providers.set(normalizeProviderDescriptors(llm?.supported_providers));
      storedProvider.set(normalizeProvider(llm?.provider));
      keyStored.set(Boolean(llm?.api_key_configured));
      failure.set("");
    }, (error) => failure.set(localizeAPIProblem(error, t("settings.aiSettings.loadError"))));
  load();
  const patch = (change: (current: AISettingsDraft) => AISettingsDraft) => draft.set(change(draft()!));
  const dirty = () => draft() !== null && JSON.stringify(draft()) !== server();
  const descriptor = () => (draft() ? findProviderDescriptor(providers(), draft()!.llm.provider) : undefined);
  async function validate(quiet = false) {
    const current = draft()!;
    const { error, response } = await api.POST("/api/v1/settings/system/validate-llm", { body: buildValidationPayload(current, keyStored(), storedProvider(), providers()) as never });
    if (!response.ok) throw error;
    if (!quiet) toast(t("settings.aiSettings.validationSuccess"), { tone: "success" });
  }
  async function run(action: () => Promise<void>, fallback: string) {
    busy.set(true);
    failure.set("");
    try {
      await action();
    } catch (error) {
      failure.set(error instanceof Error && !("type" in error) ? error.message : localizeAPIProblem(error, fallback));
    } finally {
      busy.set(false);
    }
  }
  const save = () =>
    run(async () => {
      if (draft()!.llm.agentEnabled) await validate(true);
      const { error, response } = await api.PATCH("/api/v1/settings/system", { body: buildPayload(draft()!) as never });
      if (!response.ok) throw error;
      toast(t("settings.section.saved"), { tone: "success" });
      load();
    }, t("settings.section.saveFailed"));
  return (
    <View class="gap-6">
      <Heading level={1}>{t("settings.nav.ai")}</Heading>
      {failure() ? <Alert tone="danger">{failure()}</Alert> : null}
      {draft() === null ? (
        failure() ? <Button size="sm" label={t("common.retry")} onPress={load} /> : <Spinner label={t("common.loading")} />
      ) : (
        <View class="gap-6">
          <View class="gap-3">
            <View class="gap-0.5">
              <Heading level={2}>{t("settings.aiSettings.agentTitle")}</Heading>
              <Text class="text-xs text-fg-muted">{t("settings.aiSettings.agentDescription")}</Text>
            </View>
            <Switch
              label={t("settings.aiSettings.agentEnabledLabel")}
              checked={draft()!.llm.agentEnabled}
              disabled={draft()!.llm.provider === "none"}
              onChange={(value) => patch((d) => ({ ...d, llm: { ...d.llm, agentEnabled: value } }))}
            />
            <View class="w-80">
              <Select
                label={t("settings.aiSettings.provider")}
                value={draft()!.llm.provider}
                onChange={(value) => {
                  const provider = normalizeProvider(value ?? undefined);
                  patch((d) => ({ ...d, llm: { ...d.llm, provider, agentEnabled: provider === "none" ? false : d.llm.agentEnabled } }));
                }}
                options={[{ value: "none", title: t("settings.aiSettings.providerOptions.unset") }, ...LLM_PROVIDER_IDS.filter((id) => providers().some((p) => p.id === id)).map((id) => ({ value: id, title: t(`settings.aiSettings.providerOptions.${id}`) }))]}
              />
            </View>
            <View class="w-80 gap-3">
              <Field label={t("settings.aiSettings.modelName")} value={draft()!.llm.modelName} onChange={(value) => patch((d) => ({ ...d, llm: { ...d.llm, modelName: value } }))} />
              <Field
                label={t("settings.aiSettings.baseUrl")}
                hint={descriptor()?.baseURLRequired ? undefined : undefined}
                value={draft()!.llm.baseURL}
                onChange={(value) => patch((d) => ({ ...d, llm: { ...d.llm, baseURL: value } }))}
              />
              <Field
                label={t("settings.aiSettings.apiKey")}
                hint={keyStored() ? t("settings.aiSettings.apiKeyStored") : t("settings.aiSettings.apiKeyNotStored")}
                placeholder={t("settings.aiSettings.apiKeyPlaceholder")}
                masked
                autoComplete="off"
                disabled={draft()!.llm.clearStoredKey}
                value={draft()!.llm.apiKey}
                onChange={(value) => patch((d) => ({ ...d, llm: { ...d.llm, apiKey: value } }))}
              />
              {keyStored() ? (
                <Switch
                  label={t("settings.aiSettings.clearStoredKey")}
                  checked={draft()!.llm.clearStoredKey}
                  onChange={(value) => patch((d) => ({ ...d, llm: { ...d.llm, clearStoredKey: value, apiKey: value ? "" : d.llm.apiKey } }))}
                />
              ) : null}
            </View>
            <View class="flex-row gap-2">
              <Button size="sm" label={t("settings.aiSettings.validate")} disabled={busy() || draft()!.llm.provider === "none"} onPress={() => void run(() => validate(), t("settings.aiSettings.validationError"))} />
            </View>
          </View>
          <View class="gap-3">
            <View class="gap-0.5">
              <Heading level={2}>{t("settings.aiSettings.mlTitle")}</Heading>
              <Text class="text-xs text-fg-muted">{t("settings.aiSettings.mlDescription")}</Text>
            </View>
            {ML_TASKS.filter(({ key }) => key !== "videoSemanticEnabled" || draft()!.ml.semanticEnabled).map((task) => (
              <View class="gap-0.5">
                <Switch label={t(`settings.aiSettings.taskNames.${task.name}`)} checked={draft()!.ml[task.key]} onChange={(value) => patch((d) => ({ ...d, ml: { ...d.ml, [task.key]: value } }))} />
                <Text class="pl-11 text-xs text-fg-muted">{t(`settings.aiSettings.taskDescriptions.${task.name}`)}</Text>
              </View>
            ))}
          </View>
          <View class="flex-row items-center gap-2 border-t border-border pt-3">
            <Text class="flex-1 text-xs text-fg-muted">{dirty() ? t("settings.section.unsaved") : ""}</Text>
            <Button size="sm" variant="ghost" label={t("settings.section.reset")} disabled={!dirty() || busy()} onPress={() => draft.set(JSON.parse(server()))} />
            <Button size="sm" variant="primary" label={t("settings.section.save")} disabled={!dirty() || busy()} onPress={() => void save()} />
          </View>
        </View>
      )}
    </View>
  );
}
