import { MemoryRouter, Route, Routes } from "react-router-dom";
import { describe, expect, it } from "vite-plus/test";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import BootstrapFlow from "./BootstrapFlow";

const PASSWORD = "StrongPass123";

// Real internal chain: the real registration and Primary Repository hooks;
// only the HTTP boundary is mocked.
function mockServer() {
  worker.use(
    http.post("*/api/v1/auth/register/start", () =>
      HttpResponse.json({
        token: "access-token",
        csrfToken: "csrf-token",
        user: { user_id: 1, username: "admin", role: "admin" },
      }),
    ),
    http.get("*/api/v1/auth/media-token", () =>
      HttpResponse.json({
        token: "media-token",
        expires_at: new Date(Date.now() + 3_600_000).toISOString(),
      }),
    ),
    http.post("*/api/v1/auth/security/verify", () =>
      HttpResponse.json({ security_token: "security-token" }),
    ),
    http.post("*/api/v1/auth/mfa/totp/setup", () =>
      HttpResponse.json({
        setup_token: "setup-token",
        secret: "ABCD EFGH",
        otpauth_uri: "otpauth://totp/Lumilio:admin?secret=ABCDEFGH",
      }),
    ),
    http.get("*/api/v1/setup/primary-target", () =>
      HttpResponse.json({
        setup_complete: false,
        native_host: false,
        repository_defaults: {
          storage_location: "/data/storage",
          strategy: "date",
          duplicate_handling: "rename",
        },
        default_storage: {
          path: "/data/storage",
          registered: true,
          state: "ready",
          marker_state: "valid",
        },
        target: {
          state: "creatable",
          actions: ["create", "fresh_elsewhere"],
          assessment: {
            token: "v1.setup",
            intent: "setup_primary",
            storage_location_id: "6b767057-d6f1-465c-b816-d1229f622a20",
            storage_location_kind: "default",
            directory_name: "primary",
            support: "supported",
            risks: [],
            can_create: true,
            marker_state: "absent",
          },
        },
      }),
    ),
    http.post("*/api/v1/setup/primary-repository", () =>
      HttpResponse.json({
        repository: { id: "00000000-0000-0000-0000-000000000002", name: "Primary Storage" },
        acknowledged_risks: [],
      }),
    ),
  );
}

describe("BootstrapFlow", () => {
  it("walks account, storage, security, and ends on the first photographs", async () => {
    mockServer();
    const screen = await renderWithProviders(
      <MemoryRouter initialEntries={["/bootstrap"]}>
        <Routes>
          <Route path="/bootstrap" element={<BootstrapFlow />} />
          <Route path="/" element={<p>Assets wall</p>} />
        </Routes>
      </MemoryRouter>,
      { router: false, auth: true },
    );

    const count = (current: number) =>
      screen.getByText(t("auth.bootstrap.stepCount", { current, total: 4 }), { exact: true });

    // Step 1: the account, with the count visible.
    await expect.element(count(1)).toBeVisible();
    await screen.getByLabelText(t("auth.register.username"), { exact: true }).fill("admin");
    await screen.getByLabelText(t("auth.register.password"), { exact: true }).fill(PASSWORD);
    await screen.getByLabelText(t("auth.register.confirmPassword"), { exact: true }).fill(PASSWORD);
    await screen.getByRole("button", { name: t("auth.bootstrap.admin.submit") }).click();

    // Step 2: storage.
    await expect.element(count(2)).toBeVisible();
    await screen
      .getByRole("button", { name: t("auth.bootstrap.repository.submit"), exact: true })
      .click();

    // Step 3: security is optional and skippable.
    await expect.element(count(3)).toBeVisible();
    await screen.getByRole("button", { name: t("auth.bootstrap.totp.skip") }).click();

    // Step 4: the first photographs, then the library.
    await expect.element(count(4)).toBeVisible();
    await screen.getByRole("button", { name: t("auth.bootstrap.photos.open") }).click();
    await expect.element(screen.getByText("Assets wall")).toBeVisible();
  });
});
