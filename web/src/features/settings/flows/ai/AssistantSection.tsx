import { useState } from "react";
import { Alert, Button, Input, PasswordInput, Select, Skeleton, Switch } from "@lumilio/ui";
import { LedgerPage, PageHeader, Section } from "@/components/page";
import { Group, Row } from "@/components/ledger";
import { localizeProblem } from "@/lib/http-commons/problem";
import { useI18n } from "@/lib/i18n.tsx";
import { SaveBar } from "../../components/SaveBar";
import { findProviderDescriptor, type LLMProvider } from "../../model/llmProviders";
import { useAISettingsDraft, type AISettingsDraft } from "./useAISettingsDraft";

type AgentProvider = AISettingsDraft["llm"]["provider"];
type MLKey = keyof AISettingsDraft["ml"];
type Feedback = { tone: "success" | "danger"; message: string } | null;

/** Settings, Assistant: whether it is on, which provider and model, and what Lumen may read. */
export default function AssistantSection() {
  const { t } = useI18n();
  const {
    draft,
    setDraft,
    isDirty,
    isSaving,
    save,
    reset,
    saveError,
    justSaved,
    apiKeyConfigured,
    supportedProviders,
    query: settingsQuery,
    isValidating,
    validateDraft,
  } = useAISettingsDraft();
  const [validation, setValidation] = useState<Feedback>(null);

  const providerLabels: Record<LLMProvider, string> = {
    ark: t("settings.aiSettings.providerOptions.ark", "Ark"),
    openai: t("settings.aiSettings.providerOptions.openai", "OpenAI"),
    deepseek: t("settings.aiSettings.providerOptions.deepseek", "DeepSeek"),
    ollama: t("settings.aiSettings.providerOptions.ollama", "Ollama"),
    claude: t("settings.aiSettings.providerOptions.claude", "Claude"),
    gemini: t("settings.aiSettings.providerOptions.gemini", "Gemini"),
    qwen: t("settings.aiSettings.providerOptions.qwen", "Qwen"),
    openrouter: t("settings.aiSettings.providerOptions.openrouter", "OpenRouter"),
  };

  const mlTasks: ReadonlyArray<{
    key: MLKey;
    icon: "semantic" | "video" | "species" | "ocr" | "person";
    label: string;
    description: string;
  }> = [
    {
      key: "semanticEnabled",
      icon: "semantic",
      label: t("settings.aiSettings.taskNames.semantic", "Image Semantic Analysis"),
      description: t(
        "settings.aiSettings.taskDescriptions.semantic",
        "Analyze visual meaning for similarity retrieval and zero-shot recognition.",
      ),
    },
    {
      key: "videoSemanticEnabled",
      icon: "video",
      label: t("settings.aiSettings.taskNames.videoSemantic", "Image Semantic Analysis (video)"),
      description: t(
        "settings.aiSettings.taskDescriptions.videoSemantic",
        "Embed sampled frames from videos for text search. Requires Image Semantic Analysis.",
      ),
    },
    {
      key: "bioclipEnabled",
      icon: "species",
      label: t("settings.aiSettings.taskNames.bioclip", "BioCLIP Species Recognition"),
      description: t(
        "settings.aiSettings.taskDescriptions.bioclip",
        "Identify plants, animals, and other biological subjects.",
      ),
    },
    {
      key: "ocrEnabled",
      icon: "ocr",
      label: t("settings.aiSettings.taskNames.ocr", "OCR Text Recognition"),
      description: t(
        "settings.aiSettings.taskDescriptions.ocr",
        "Read visible text inside photos.",
      ),
    },
    {
      key: "faceEnabled",
      icon: "person",
      label: t("settings.aiSettings.taskNames.face", "Person Recognition"),
      description: t(
        "settings.aiSettings.taskDescriptions.face",
        "Detect and group recognizable faces.",
      ),
    },
  ];

  const handleValidate = async () => {
    setValidation(null);
    try {
      await validateDraft();
      setValidation({
        tone: "success",
        message: t(
          "settings.aiSettings.validationSuccess",
          "LLM configuration validated successfully.",
        ),
      });
    } catch (error) {
      setValidation({
        tone: "danger",
        message: localizeProblem(
          error,
          t,
          t("settings.aiSettings.validationError", "Failed to validate LLM configuration."),
        ),
      });
    }
  };

  const header = <PageHeader title={t("settings.nav.assistant", "Assistant")} />;

  if (settingsQuery.isError) {
    return (
      <LedgerPage header={header}>
        <Alert
          tone="warning"
          action={
            <Button size="sm" onClick={() => void settingsQuery.refetch()}>
              {t("common.retry", "Retry")}
            </Button>
          }
        >
          {t("settings.aiSettings.loadError", "Failed to load AI settings.")}
        </Alert>
      </LedgerPage>
    );
  }

  if (settingsQuery.isLoading || !draft) {
    return (
      <LedgerPage header={header}>
        <div className="flex flex-col gap-2" aria-busy="true">
          <Skeleton className="h-11 w-full" />
          <Skeleton className="h-11 w-full" />
          <Skeleton className="h-11 w-full" />
        </div>
      </LedgerPage>
    );
  }

  const descriptor = findProviderDescriptor(supportedProviders, draft.llm.provider);
  const busy = isSaving || isValidating;
  const edit = (next: AISettingsDraft) => {
    setValidation(null);
    setDraft(next);
  };

  return (
    <LedgerPage header={header}>
      <form
        className="contents"
        onSubmit={(event) => {
          event.preventDefault();
          void handleValidate();
        }}
      >
        <Section
          label={t("settings.aiSettings.agentTitle", "Lumilio Agent")}
          description={t(
            "settings.aiSettings.agentDescription",
            "Configure the server-side LLM provider and credentials used by the agent.",
          )}
        >
          <Group>
            <Row
              icon="assistant"
              name={t("settings.aiSettings.capabilityTitle", "What the assistant can do")}
              description={t(
                "settings.aiSettings.capabilityDescription",
                "It answers questions about your Assets and finds them for you. Everything else works fully without it.",
              )}
            />
            <Row
              name={t("settings.aiSettings.agentEnabledLabel", "Enable Lumilio Agent")}
              action={
                <Switch
                  aria-label={t("settings.aiSettings.agentEnabledLabel", "Enable Lumilio Agent")}
                  checked={draft.llm.agentEnabled}
                  onCheckedChange={(agentEnabled) =>
                    edit({ ...draft, llm: { ...draft.llm, agentEnabled } })
                  }
                />
              }
            />
            <Row
              name={t("settings.aiSettings.provider", "Provider")}
              action={
                <Select
                  aria-label={t("settings.aiSettings.provider", "Provider")}
                  className="w-36 sm:w-44"
                  value={draft.llm.provider}
                  onValueChange={(value) => {
                    const provider = value as AgentProvider;
                    edit({
                      ...draft,
                      llm: {
                        ...draft.llm,
                        provider,
                        agentEnabled: provider === "none" ? false : draft.llm.agentEnabled,
                        // A stored secret belongs to the previous provider. The
                        // server clears it on provider change unless a replacement
                        // is supplied in the same save.
                        apiKey: "",
                        clearStoredKey: false,
                      },
                    });
                  }}
                  options={[
                    {
                      value: "none",
                      label: t("settings.aiSettings.providerOptions.unset", "Not set"),
                    },
                    ...supportedProviders.map(({ id }) => ({
                      value: id,
                      label: providerLabels[id],
                    })),
                  ]}
                />
              }
            />
            <Row
              name={t("settings.aiSettings.modelName", "Model name")}
              action={
                <Input
                  size="sm"
                  className="w-40 sm:w-56"
                  aria-label={t("settings.aiSettings.modelName", "Model name")}
                  value={draft.llm.modelName}
                  onChange={(event) =>
                    edit({ ...draft, llm: { ...draft.llm, modelName: event.target.value } })
                  }
                />
              }
            />
            <Row
              name={t("settings.aiSettings.baseUrl", "Base URL")}
              description={
                descriptor?.baseURLRequired
                  ? t(
                      "settings.aiSettings.baseUrlRequiredDescription",
                      "Required for the selected provider.",
                    )
                  : t(
                      "settings.aiSettings.baseUrlDescription",
                      "Optional override for provider-compatible endpoints.",
                    )
              }
              action={
                <Input
                  size="sm"
                  className="w-40 sm:w-56"
                  aria-label={t("settings.aiSettings.baseUrl", "Base URL")}
                  autoComplete="off"
                  spellCheck={false}
                  required={descriptor?.baseURLRequired}
                  value={draft.llm.baseURL}
                  onChange={(event) =>
                    edit({ ...draft, llm: { ...draft.llm, baseURL: event.target.value } })
                  }
                />
              }
            />
            <Row
              name={t("settings.aiSettings.apiKey", "API key")}
              description={
                apiKeyConfigured
                  ? t("settings.aiSettings.apiKeyStored", "An API key is stored.")
                  : t("settings.aiSettings.apiKeyNotStored", "No API key is stored.")
              }
              action={
                <PasswordInput
                  size="sm"
                  className="w-40 sm:w-56"
                  aria-label={t("settings.aiSettings.apiKey", "API key")}
                  autoComplete="new-password"
                  spellCheck={false}
                  value={draft.llm.apiKey}
                  disabled={draft.llm.clearStoredKey}
                  placeholder={t("settings.aiSettings.apiKeyPlaceholder", "Enter a new API key")}
                  onChange={(event) =>
                    edit({ ...draft, llm: { ...draft.llm, apiKey: event.target.value } })
                  }
                />
              }
            />
            <Row
              name={t("settings.aiSettings.clearStoredKey", "Clear stored API key")}
              action={
                <Switch
                  aria-label={t("settings.aiSettings.clearStoredKey", "Clear stored API key")}
                  checked={draft.llm.clearStoredKey}
                  onCheckedChange={(clearStoredKey) =>
                    edit({
                      ...draft,
                      llm: {
                        ...draft.llm,
                        clearStoredKey,
                        apiKey: clearStoredKey ? "" : draft.llm.apiKey,
                      },
                    })
                  }
                />
              }
            />
          </Group>
          {validation ? <Alert tone={validation.tone}>{validation.message}</Alert> : null}
        </Section>

        <Section
          label={t("settings.aiSettings.mlTitle", "Lumen Intelligence")}
          description={t(
            "settings.aiSettings.mlDescription",
            "Choose what a connected Lumen node may read from your Assets. Browsing and search by name work without one.",
          )}
        >
          <Group>
            {mlTasks
              // Video semantic search is a sub-capability of semantic search (it
              // reuses the same model, space, and query path), so it is only shown
              // once semantic search itself is enabled.
              .filter(({ key }) => key !== "videoSemanticEnabled" || draft.ml.semanticEnabled)
              .map(({ key, icon, label, description }) => (
                <Row
                  key={key}
                  icon={icon}
                  name={label}
                  description={description}
                  action={
                    <Switch
                      aria-label={label}
                      checked={draft.ml[key]}
                      onCheckedChange={(checked) => {
                        const nextMl = { ...draft.ml, [key]: checked };
                        // Turning the parent off also turns off the subordinate
                        // video toggle so a hidden "on" value is never persisted.
                        if (key === "semanticEnabled" && !checked) {
                          nextMl.videoSemanticEnabled = false;
                        }
                        edit({ ...draft, ml: nextMl });
                      }}
                    />
                  }
                />
              ))}
          </Group>
          <SaveBar
            dirty={isDirty}
            saving={isSaving}
            saved={justSaved}
            error={saveError}
            canSave={isDirty && !busy}
            onSave={() => {
              setValidation(null);
              save();
            }}
            onReset={() => {
              setValidation(null);
              reset();
            }}
            extra={
              <Button type="submit" variant="outline" pending={isValidating} disabled={isSaving}>
                {t("settings.aiSettings.validate", "Validate connection")}
              </Button>
            }
          />
        </Section>
      </form>
    </LedgerPage>
  );
}
