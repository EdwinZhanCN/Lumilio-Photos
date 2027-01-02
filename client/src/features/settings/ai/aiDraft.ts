// Lumi Agent's settings draft: the draft from the Server's settings, the save
// payload, and the validation request.
import type { components } from "lumilio-api";
import { findProviderDescriptor, normalizeProvider, type AgentProvider, type LLMProviderDescriptor } from "./llmProviders";

type UpdateSystemSettings = components["schemas"]["UpdateSystemSettingsDTO"];
type ValidateLLMDraft = components["schemas"]["ValidateLLMSettingsRequestDTO"];
type SystemSettings = components["schemas"]["SystemSettingsDTO"];

export interface AISettingsDraft {
  llm: {
    agentEnabled: boolean;
    provider: AgentProvider;
    modelName: string;
    baseURL: string;
    apiKey: string;
    clearStoredKey: boolean;
  };
}

export function buildPayload(draft: AISettingsDraft): UpdateSystemSettings {
  const payload: UpdateSystemSettings = {
    llm: {
      agent_enabled: draft.llm.agentEnabled,
      // `none` is an explicit update sentinel and is normalized to an empty
      // stored provider by the service.
      provider: draft.llm.provider,
      model_name: draft.llm.modelName.trim(),
      base_url: draft.llm.baseURL.trim(),
    },
  };

  if (draft.llm.clearStoredKey) {
    payload.llm = { ...payload.llm, api_key: "" };
  } else if (draft.llm.apiKey.trim()) {
    payload.llm = { ...payload.llm, api_key: draft.llm.apiKey.trim() };
  }
  return payload;
}

export function buildValidationPayload(draft: AISettingsDraft, apiKeyConfigured: boolean, storedProvider: AgentProvider, supportedProviders: readonly LLMProviderDescriptor[]): ValidateLLMDraft {
  if (draft.llm.provider === "none") {
    throw new Error("Select an LLM provider before validation");
  }
  if (!draft.llm.modelName.trim()) {
    throw new Error("Enter a model name before validation");
  }

  const descriptor = findProviderDescriptor(supportedProviders, draft.llm.provider);
  if (!descriptor) {
    throw new Error("The selected LLM provider is not supported by this server");
  }
  if (descriptor.baseURLRequired && !draft.llm.baseURL.trim()) {
    throw new Error("Enter the provider base URL before validation");
  }
  const apiKey = draft.llm.clearStoredKey ? "" : draft.llm.apiKey.trim();
  const canUseStoredKey = !apiKey && !draft.llm.clearStoredKey && apiKeyConfigured && draft.llm.provider === storedProvider;
  if (descriptor.apiKeyRequired && !apiKey && !canUseStoredKey) {
    throw new Error("Enter an API key for the selected provider before validation");
  }
  return {
    provider: draft.llm.provider,
    model_name: draft.llm.modelName.trim(),
    base_url: draft.llm.baseURL.trim(),
    ...(apiKey ? { api_key: apiKey } : {}),
    use_stored_api_key: canUseStoredKey,
  };
}

export function toServerDraft(data: SystemSettings | undefined): AISettingsDraft | undefined {
  if (!data) return undefined;
  return {
    llm: {
      agentEnabled: Boolean(data.llm?.agent_enabled),
      provider: normalizeProvider(data.llm?.provider),
      modelName: data.llm?.model_name ?? "",
      baseURL: data.llm?.base_url ?? "",
      apiKey: "",
      clearStoredKey: false,
    },
  };
}
