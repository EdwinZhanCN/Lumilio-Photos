import { describe, expect, it } from "vite-plus/test";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import ServerSection from "./ServerSection";

const settings = {
  llm: { agent_enabled: false, provider: "", model_name: "", api_key_configured: false },
  ml: {},
  backup: { enabled: true, interval_hours: 24, keep_last: 14 },
  geocoding: {
    provider: "disabled" as const,
    nominatim_endpoint: "https://nominatim.openstreetmap.org/reverse",
    language: "en",
    user_agent: "Lumilio-Photos/1.0",
  },
  updated_at: "2026-08-13T12:00:00Z",
};

function mockServer(insecure: boolean) {
  worker.use(
    http.get("*/api/v1/settings/system", () => HttpResponse.json(settings)),
    http.get("*/api/v1/settings/backups", () => HttpResponse.json({ backups: [] })),
    http.get("*/api/v1/settings/backups/restore-operations/latest", () =>
      HttpResponse.json({ message: "none" }, { status: 404 }),
    ),
    http.get("*/api/v1/settings/runtime-info", () =>
      HttpResponse.json({ environment: "production", tls_mode: "off" }),
    ),
    http.get("*/api/v1/auth/browser-capabilities", () =>
      HttpResponse.json({ insecure_transport: insecure, current_origin: "http://lumilio.test" }),
    ),
  );
}

describe("ServerSection", () => {
  it("warns about an unencrypted connection in an alert", async () => {
    mockServer(true);

    const screen = await renderWithProviders(<ServerSection />);

    await expect
      .element(
        screen.getByRole("alert").filter({ hasText: t("auth.browserSecurity.insecureTitle") }),
      )
      .toBeVisible();
  });

  it("states the runtime configuration and an empty backup list", async () => {
    mockServer(false);

    const screen = await renderWithProviders(<ServerSection />);

    await expect
      .element(screen.getByRole("heading", { name: t("settings.nav.server"), level: 1 }))
      .toBeVisible();
    await expect
      .element(screen.getByText(t("settings.serverSettings.runtimeFields.environment")))
      .toBeVisible();
    await expect.element(screen.getByText(t("settings.serverSettings.backup.empty"))).toBeVisible();
  });
});
