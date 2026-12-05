import { describe, expect, it } from "vite-plus/test";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import type { components } from "@/lib/http-commons/schema.d.ts";
import SharedLinks from "./SharedLinksFlow";

type Link = components["schemas"]["ShareLinkDTO"];

const past = new Date(Date.now() - 86_400_000).toISOString();
const future = new Date(Date.now() + 10 * 86_400_000).toISOString();

function link(
  fields: Pick<Link, "share_id" | "title" | "status" | "source_kind" | "asset_count"> &
    Partial<Link>,
): Link {
  return {
    allow_download: false,
    include_originals: false,
    created_at: past,
    updated_at: past,
    expires_at: future,
    view_count: 0,
    ...fields,
  };
}

const links = [
  link({
    share_id: "a",
    title: "Summer Trip",
    status: "active",
    source_kind: "album",
    asset_count: 12,
    expires_at: future,
  }),
  link({
    share_id: "b",
    title: "Old Trip",
    status: "active",
    source_kind: "album",
    asset_count: 3,
    expires_at: past,
  }),
  link({
    share_id: "c",
    title: "Gone Trip",
    status: "revoked",
    source_kind: "asset_snapshot",
    asset_count: 1,
  }),
];

function listLinks(items: Link[]) {
  worker.use(http.get("*/api/v1/share-links", () => HttpResponse.json({ items })));
}

describe("SharedLinks", () => {
  it("lists links with state filters that carry counts", async () => {
    listLinks(links);
    const screen = await renderWithProviders(<SharedLinks />);

    await expect.element(screen.getByText("Summer Trip")).toBeInTheDocument();
    await expect
      .element(screen.getByRole("tab", { name: new RegExp(t("share.manage.filters.expired")) }))
      .toBeInTheDocument();

    await screen.getByRole("tab", { name: new RegExp(t("share.manage.filters.revoked")) }).click();
    await expect.element(screen.getByText("Gone Trip")).toBeInTheDocument();
    await expect.element(screen.getByText("Summer Trip")).not.toBeInTheDocument();
  });

  it("names the object and the consequence before revoking", async () => {
    listLinks(links);
    let revoked = false;
    worker.use(
      http.post("*/api/v1/share-links/a/revoke", () => {
        revoked = true;
        return HttpResponse.json({ ...links[0], status: "revoked" });
      }),
    );
    const screen = await renderWithProviders(<SharedLinks />);

    const row = screen.getByRole("row").filter({ hasText: "Summer Trip" });
    await row.getByRole("button", { name: t("common.moreActions") }).click();
    await screen
      .getByRole("menuitem", { name: t("share.manage.actions.revoke"), exact: true })
      .click();

    const dialog = screen.getByRole("alertdialog");
    await expect
      .element(dialog.getByText(t("share.manage.revoke.title", { name: "Summer Trip" })))
      .toBeInTheDocument();
    expect(revoked).toBe(false);
    await dialog.getByRole("button", { name: t("share.manage.revoke.confirm") }).click();
    await expect.poll(() => revoked).toBe(true);
  });

  it("shows the empty state when nothing is shared", async () => {
    listLinks([]);
    const screen = await renderWithProviders(<SharedLinks />);
    await expect
      .element(screen.getByRole("heading", { name: t("share.manage.emptyTitle") }))
      .toBeInTheDocument();
  });

  it("shows the error state with a retry", async () => {
    worker.use(
      http.get("*/api/v1/share-links", () => HttpResponse.json({ title: "boom" }, { status: 500 })),
    );
    const screen = await renderWithProviders(<SharedLinks />);
    await expect
      .element(screen.getByRole("button", { name: t("common.retry") }))
      .toBeInTheDocument();
  });
});
