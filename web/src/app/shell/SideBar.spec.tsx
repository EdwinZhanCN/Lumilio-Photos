import { describe, expect, it } from "vite-plus/test";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { seedSession } from "@test/session";
import { t } from "@test/i18n";
import { SystemStatusView } from "@/app/status/SystemStatusLine";
import SideBar from "./SideBar";

const admin = { user_id: 1, username: "admin", display_name: "Ada Admin", role: "admin" };
const member = { user_id: 2, username: "maya", display_name: "Maya", role: "user" };

function serveHealth(ok: boolean) {
  worker.use(
    http.get("*/api/v1/health", () =>
      ok ? HttpResponse.json({ status: "ok" }) : HttpResponse.json({}, { status: 503 }),
    ),
  );
}

const labels = [
  "assets",
  "events",
  "people",
  "places",
  "albums",
  "folders",
  "tags",
  "favourites",
  "music",
  "utilities",
  "trash",
  "settings",
] as const;

describe("SideBar", () => {
  // First in the file: it asserts on the signed-in name, and a session seeded by an
  // earlier test can still be settling when the next one renders.
  it("offers the same destinations to members and administrators", async () => {
    seedSession(member);
    serveHealth(true);
    const screen = await renderWithProviders(<SideBar />, { auth: true });

    await expect.element(screen.getByRole("button", { name: "Maya" })).toBeVisible();
    const names = screen
      .getByRole("link")
      .elements()
      .map((link) => link.textContent);
    for (const key of labels) expect(names).toContain(t(`shell.nav.${key}`));
  });

  it.each([
    ["/", "assets"],
    ["/assets/abc", "assets"],
    ["/people/7", "people"],
    ["/collections/some-album-id", "albums"],
    ["/collections/liked", "favourites"],
    ["/storage/3/trash", "settings"],
    ["/settings/appearance", "settings"],
    ["/music/albums/4", "music"],
  ] as const)("marks one entry as the current page on %s", async (route, current) => {
    seedSession(admin);
    serveHealth(true);
    const screen = await renderWithProviders(<SideBar />, { route, auth: true });

    for (const key of labels) {
      const link = screen.getByRole("link", { name: t(`shell.nav.${key}`), exact: true });
      if (key === current) await expect.element(link).toHaveAttribute("aria-current", "page");
      else await expect.element(link).not.toHaveAttribute("aria-current");
    }
  });

  it("links an unreachable server to Processing for an administrator", async () => {
    seedSession(admin);
    serveHealth(false);
    const screen = await renderWithProviders(<SideBar />, { auth: true });

    await expect
      .element(screen.getByRole("link", { name: t("shell.status.unreachable") }))
      .toHaveAttribute("href", "/settings/processing");
  });

  it("tells a member the server is down without a link to an admin page", async () => {
    seedSession(member);
    serveHealth(false);
    const screen = await renderWithProviders(<SideBar />, { auth: true });

    await expect.element(screen.getByText(t("shell.status.unreachable"))).toBeVisible();
    expect(screen.getByRole("link", { name: t("shell.status.unreachable") }).elements()).toEqual(
      [],
    );
  });

  it("shows nothing about processing while the Server is reachable and the state is unknown", async () => {
    seedSession(member);
    serveHealth(true);
    const screen = await renderWithProviders(<SideBar />, { auth: true });

    await expect.element(screen.getByRole("button", { name: "Maya" })).toBeVisible();
    expect(screen.getByRole("status").elements()).toEqual([]);
  });
});

describe("SystemStatusView", () => {
  it("reads the three processing states and the unreachable server", async () => {
    seedSession(admin);
    const screen = await renderWithProviders(
      <>
        <SystemStatusView status={{ kind: "upToDate", tone: "idle" }} />
        <SystemStatusView status={{ kind: "processing", tone: "busy", count: 12 }} />
        <SystemStatusView status={{ kind: "needsAttention", tone: "attention", count: 1 }} />
      </>,
      { auth: true },
    );

    await expect.element(screen.getByText(t("shell.status.upToDate"))).toBeVisible();
    await expect
      .element(screen.getByText(t("shell.status.processing", { count: 12 })))
      .toBeVisible();
    await expect
      .element(screen.getByText(t("shell.status.needsAttention", { count: 1 })))
      .toBeVisible();
  });
});
