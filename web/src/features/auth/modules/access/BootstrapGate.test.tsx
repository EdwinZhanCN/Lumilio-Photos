import { describe, expect, it } from "vite-plus/test";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import BootstrapGate from "./BootstrapGate";

describe("BootstrapGate", () => {
  it("says what failed in one sentence and offers one retry", async () => {
    worker.use(http.get("*/api/v1/setup/status", () => HttpResponse.error()));
    const screen = await renderWithProviders(
      <BootstrapGate>
        <p>app</p>
      </BootstrapGate>,
      { auth: true },
    );
    await expect
      .element(screen.getByText(t("auth.bootstrap.gate.statusError"), { exact: true }))
      .toBeVisible();
    await expect
      .element(screen.getByRole("button", { name: t("common.retry"), exact: true }))
      .toBeVisible();
  });

  it("renders its children once setup is complete", async () => {
    worker.use(
      http.get("*/api/v1/setup/status", () =>
        HttpResponse.json({
          phase: "ready",
          admin_initialized: true,
          primary_repository_initialized: true,
        }),
      ),
    );
    const screen = await renderWithProviders(
      <BootstrapGate>
        <p>app</p>
      </BootstrapGate>,
      { auth: true },
    );
    await expect.element(screen.getByText("app")).toBeVisible();
  });
});
