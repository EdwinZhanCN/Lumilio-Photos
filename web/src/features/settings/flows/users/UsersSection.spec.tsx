import { beforeEach, describe, expect, it, vi } from "vite-plus/test";
import { page } from "vite-plus/test/browser";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { seedSession } from "@test/session";
import { t } from "@test/i18n";
import type { components } from "@/lib/http-commons/schema";
import UsersSection from "./UsersSection";

type ManagedUserDTO = components["schemas"]["ManagedUserDTO"];

// PhotoPicker (the heavy asset browser, only mounted when picking an avatar) is
// the boundary of this flow spec. The real auth bootstrap, users query and
// admin-update mutation all run against MSW.
vi.mock("@/features/assets/picker", () => ({ default: () => <div>photo-picker</div> }));

const alex = {
  user_id: 2,
  username: "alex",
  display_name: "Alex",
  avatar_asset_id: "asset-1",
  role: "user",
  is_active: true,
  asset_count: 0,
  album_count: 0,
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
  permissions: [],
} satisfies ManagedUserDTO;

describe("UsersSection", () => {
  beforeEach(() => {
    seedSession({ user_id: 1, username: "admin", role: "admin" });
  });

  it("submits an explicit empty avatar value when an admin clears a user avatar", async () => {
    let updateBody: unknown;
    worker.use(
      http.get("*/api/v1/users", () => HttpResponse.json({ users: [alex], total: 1 })),
      http.patch("*/api/v1/users/:id", async ({ request }) => {
        updateBody = await request.json();
        return HttpResponse.json({ ...alex, avatar_asset_id: "" });
      }),
    );

    const screen = await renderWithProviders(<UsersSection />, { router: false, auth: true });

    await screen.getByRole("row", { name: "Alex" }).click();
    await screen.getByRole("button", { name: t("settings.users.removeAvatar") }).click();
    await screen.getByRole("button", { name: t("settings.users.save") }).click();

    await vi.waitFor(() => {
      expect(updateBody).toEqual({
        username: "alex",
        display_name: "Alex",
        avatar_asset_id: "",
        role: "user",
        is_active: true,
      });
    });
  });

  it("lists each account with its role, state and last sign-in", async () => {
    worker.use(
      http.get("*/api/v1/users", () =>
        HttpResponse.json({
          users: [
            { ...alex, last_login: undefined },
            { ...alex, user_id: 3, username: "bo", display_name: "Bo", is_active: false },
          ],
          total: 2,
        }),
      ),
    );

    await page.viewport(1280, 800);
    const screen = await renderWithProviders(<UsersSection />, { router: false, auth: true });

    await expect.element(screen.getByRole("row", { name: "Alex" })).toBeVisible();
    await expect.element(screen.getByText(t("settings.users.neverLoggedIn")).first()).toBeVisible();
    await expect.element(screen.getByText(t("settings.users.inactive"))).toBeVisible();

    // On a phone the table keeps name and role and drops the rest rather than scroll sideways.
    await page.viewport(390, 800);
    await expect.element(screen.getByRole("row", { name: "Alex" })).toBeVisible();
    await expect.element(screen.getByText(t("settings.users.inactive"))).not.toBeVisible();
    const table = screen.getByRole("table").element() as HTMLElement;
    expect(table.parentElement!.scrollWidth).toBeLessThanOrEqual(table.parentElement!.clientWidth);
  });

  it("offers a retry when the users cannot be loaded", async () => {
    worker.use(
      http.get("*/api/v1/users", () =>
        HttpResponse.json({ message: "unavailable" }, { status: 500 }),
      ),
    );

    const screen = await renderWithProviders(<UsersSection />, { router: false, auth: true });

    await expect.element(screen.getByText(t("settings.users.loadError"))).toBeVisible();
    await expect.element(screen.getByRole("button", { name: t("common.retry") })).toBeVisible();
  });
});
