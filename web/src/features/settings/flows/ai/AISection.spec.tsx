import { describe, expect, it, vi } from "vite-plus/test";
import { userEvent } from "vite-plus/test/browser";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import type { components } from "@/lib/http-commons/schema";
import AISection from "./AISection";

type SystemSettingsDTO = components["schemas"]["SystemSettingsDTO"];

const settingsResponse = {
  llm: {
    agent_enabled: false,
    provider: "",
    model_name: "",
    base_url: "",
    api_key_configured: false,
    supported_providers: [
      { id: "ark", api_key_required: true, base_url_required: false },
      { id: "openai", api_key_required: true, base_url_required: false },
      { id: "deepseek", api_key_required: true, base_url_required: false },
      { id: "ollama", api_key_required: false, base_url_required: true },
      { id: "claude", api_key_required: true, base_url_required: false },
      { id: "gemini", api_key_required: true, base_url_required: false },
      { id: "qwen", api_key_required: true, base_url_required: true },
      { id: "openrouter", api_key_required: true, base_url_required: false },
      { id: "future-provider", api_key_required: true, base_url_required: false },
    ],
  },
  ml: {
    semantic_enabled: false,
    video_semantic_enabled: false,
    bioclip_enabled: false,
    ocr_enabled: false,
    face_enabled: false,
    video_max_frames: 8,
    video_long_threshold_seconds: 600,
    video_scene_threshold: 0.3,
  },
  backup: { enabled: false, interval_hours: 24, keep_last: 14 },
  geocoding: {
    provider: "disabled",
    nominatim_endpoint: "https://nominatim.openstreetmap.org/reverse",
    language: "en",
    user_agent: "Lumilio-Photos/1.0",
  },
  updated_at: "2026-08-18T00:00:00Z",
} satisfies SystemSettingsDTO;

describe("AISection", () => {
  it("renders server-advertised providers and validates Qwen with its requirements", async () => {
    let validationBody: unknown;
    worker.use(
      http.get("*/api/v1/settings/system", () => HttpResponse.json(settingsResponse)),
      http.post("*/api/v1/settings/system/validate-llm", async ({ request }) => {
        validationBody = await request.json();
        return HttpResponse.json({ valid: true });
      }),
    );

    const screen = await renderWithProviders(<AISection />);

    const providerControl = screen.getByRole("combobox", {
      name: t("settings.aiSettings.provider"),
    });
    for (const label of [
      "Ark",
      "OpenAI",
      "DeepSeek",
      "Ollama",
      "Claude",
      "Gemini",
      "Qwen",
      "OpenRouter",
    ]) {
      await providerControl.click();
      await screen.getByRole("option", { name: label }).click();
      await expect.element(providerControl).toMatchTextContent(label);
    }
    await providerControl.click();
    await expect
      .element(screen.getByRole("option", { name: "future-provider" }))
      .not.toBeInTheDocument();
    await screen.getByRole("option", { name: "Qwen" }).click();
    await expect
      .element(screen.getByText(t("settings.aiSettings.baseUrlRequiredDescription")))
      .toBeVisible();
    await screen.getByLabelText(t("settings.aiSettings.modelName")).fill("qwen-plus");
    await screen
      .getByLabelText(t("settings.aiSettings.baseUrl"))
      .fill("https://dashscope.example/v1");
    await screen
      .getByLabelText(t("settings.aiSettings.apiKey"), { exact: true })
      .fill("draft-secret");
    await screen.getByRole("button", { name: t("settings.aiSettings.validate") }).click();

    await vi.waitFor(() => {
      expect(validationBody).toEqual({
        provider: "qwen",
        model_name: "qwen-plus",
        base_url: "https://dashscope.example/v1",
        api_key: "draft-secret",
        use_stored_api_key: false,
      });
    });
    await expect
      .element(screen.getByText(t("settings.aiSettings.validationSuccess")))
      .toBeVisible();
  });

  it("uses DeepSeek's adapter endpoint and submits credentials through the form", async () => {
    let validationBody: unknown;
    worker.use(
      http.get("*/api/v1/settings/system", () => HttpResponse.json(settingsResponse)),
      http.post("*/api/v1/settings/system/validate-llm", async ({ request }) => {
        validationBody = await request.json();
        return HttpResponse.json({ valid: true });
      }),
    );

    const screen = await renderWithProviders(<AISection />);
    const providerControl = screen.getByRole("combobox", {
      name: t("settings.aiSettings.provider"),
    });
    await providerControl.click();
    await screen.getByRole("option", { name: "DeepSeek" }).click();
    await expect
      .element(screen.getByText(t("settings.aiSettings.baseUrlDescription")))
      .toBeVisible();
    await screen.getByLabelText(t("settings.aiSettings.modelName")).fill("deepseek-v4-flash");
    const apiKey = screen.getByLabelText(t("settings.aiSettings.apiKey"), { exact: true });
    await apiKey.fill("draft-secret");
    await userEvent.keyboard("{Enter}");

    await vi.waitFor(() => {
      expect(validationBody).toEqual({
        provider: "deepseek",
        model_name: "deepseek-v4-flash",
        base_url: "",
        api_key: "draft-secret",
        use_stored_api_key: false,
      });
    });
  });

  it("says what the agent does and that everything works without it", async () => {
    worker.use(http.get("*/api/v1/settings/system", () => HttpResponse.json(settingsResponse)));

    const screen = await renderWithProviders(<AISection />);

    await expect
      .element(screen.getByText(t("settings.aiSettings.capabilityDescription")))
      .toBeVisible();
  });

  it("offers a retry when the settings cannot be loaded", async () => {
    let attempts = 0;
    worker.use(
      http.get("*/api/v1/settings/system", () => {
        attempts += 1;
        return attempts === 1
          ? HttpResponse.json({ message: "unavailable" }, { status: 500 })
          : HttpResponse.json(settingsResponse);
      }),
    );

    const screen = await renderWithProviders(<AISection />);

    await expect.element(screen.getByText(t("settings.aiSettings.loadError"))).toBeVisible();
    await screen.getByRole("button", { name: t("common.retry") }).click();
    await expect
      .element(screen.getByRole("combobox", { name: t("settings.aiSettings.provider") }))
      .toBeVisible();
  });

  it("keeps Save disabled until something changes", async () => {
    worker.use(http.get("*/api/v1/settings/system", () => HttpResponse.json(settingsResponse)));

    const screen = await renderWithProviders(<AISection />);

    const save = screen.getByRole("button", { name: t("settings.section.save"), exact: true });
    await expect.element(save).toBeDisabled();
    await screen.getByLabelText(t("settings.aiSettings.modelName")).fill("model-x");
    await expect.element(save).toBeEnabled();
  });
});
