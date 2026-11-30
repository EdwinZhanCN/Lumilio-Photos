import { describe, expect, it } from "vite-plus/test";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { seedSession } from "@test/session";
import { t } from "@test/i18n";
import CloudSection from "./CloudSection";

const provider = {
  id: "icloud",
  title: "iCloud",
  description: "Import from iCloud.",
  status: "enabled",
  form_fields: [],
};

function mockCloud(credentials: unknown[]) {
  worker.use(
    http.get("*/api/v1/cloud/providers", () => HttpResponse.json({ providers: [provider] })),
    http.get("*/api/v1/cloud/credentials", () => HttpResponse.json({ credentials })),
  );
}

describe("CloudSection", () => {
  it("says so when no credential is connected", async () => {
    seedSession({ user_id: 1, username: "member", role: "user" });
    mockCloud([]);

    const screen = await renderWithProviders(<CloudSection />, { auth: true });

    await expect.element(screen.getByText(t("settings.cloud.empty"))).toBeVisible();
    await expect
      .element(screen.getByRole("heading", { name: t("settings.nav.cloudImport"), level: 1 }))
      .toBeVisible();
  });

  it("shows each source with its state and one action, and asks before disconnecting", async () => {
    seedSession({ user_id: 1, username: "member", role: "user" });
    let disconnected = false;
    mockCloud([
      {
        id: "c1",
        display_name: "Family iCloud",
        provider: "icloud",
        provider_title: "iCloud",
        masked_identity: "f***@example.com",
        status: "connected",
      },
    ]);
    worker.use(
      http.post("*/api/v1/cloud/credentials/:id/disconnect", () => {
        disconnected = true;
        return HttpResponse.json({});
      }),
    );

    const screen = await renderWithProviders(<CloudSection />, { auth: true });

    await expect.element(screen.getByText("Family iCloud")).toBeVisible();
    await expect.element(screen.getByText(t("settings.cloud.status.connected"))).toBeVisible();
    await screen.getByRole("button", { name: t("settings.cloud.disconnect"), exact: true }).click();
    await expect.element(screen.getByRole("alertdialog")).toBeVisible();
    expect(disconnected).toBe(false);
    await screen
      .getByRole("button", {
        name: t("settings.cloud.disconnectConfirm", { name: "Family iCloud" }),
      })
      .click();
    await expect.poll(() => disconnected).toBe(true);
  });

  it("offers a retry when the credentials cannot be loaded", async () => {
    seedSession({ user_id: 1, username: "member", role: "user" });
    worker.use(
      http.get("*/api/v1/cloud/providers", () => HttpResponse.json({ providers: [provider] })),
      http.get("*/api/v1/cloud/credentials", () =>
        HttpResponse.json({ message: "unavailable" }, { status: 500 }),
      ),
    );

    const screen = await renderWithProviders(<CloudSection />, { auth: true });

    await expect.element(screen.getByText(t("settings.cloud.loadError"))).toBeVisible();
    await expect.element(screen.getByRole("button", { name: t("common.retry") })).toBeVisible();
  });
});
