import { describe, expect, it, vi } from "vite-plus/test";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import { Group } from "@/components/ledger";
import RepositoryRows, { useRepositoryColumns } from "./RepositoryRows";
import type { RepositoryRow } from "./storageViewModel";

function Rows({
  subject,
  nativeHostAvailable,
  onCommand,
}: {
  subject: RepositoryRow;
  nativeHostAvailable: boolean;
  onCommand: () => void;
}) {
  const columns = useRepositoryColumns();
  return (
    <Group columns={columns}>
      <RepositoryRows
        rows={[subject]}
        onCommand={onCommand}
        nativeHostAvailable={nativeHostAvailable}
        scanningIds={new Set()}
      />
    </Group>
  );
}

function row(overrides: Partial<RepositoryRow>): RepositoryRow {
  return {
    id: "repo-1",
    name: "Archive",
    role: "regular",
    state: "available",
    assetCount: 1,
    verification: "verified",
    storageLocationId: "loc-1",
    storage: { kind: "system", mountPath: "/" },
    filesystem: "apfs",
    capacity: null,
    actions: ["verify", "rename", "detach"],
    unavailableActions: [],
    ...overrides,
  };
}

async function render(subject: RepositoryRow, nativeHostAvailable = true) {
  worker.use(
    http.get("*/api/v1/storage/repositories/:id/verifications/latest", () =>
      HttpResponse.json({}, { status: 404 }),
    ),
  );
  return renderWithProviders(
    <Rows subject={subject} nativeHostAvailable={nativeHostAvailable} onCommand={vi.fn()} />,
  );
}

async function openMenu(subject: RepositoryRow, nativeHostAvailable = true) {
  const screen = await render(subject, nativeHostAvailable);
  await screen
    .getByRole("button", {
      name: t("storagePanel.actionsFor", {
        defaultValue: "Actions for {{name}}",
        name: subject.name,
      }),
      exact: true,
    })
    .click();
  return [...document.querySelectorAll('[role="menuitem"]')].map((item) =>
    item.textContent?.trim(),
  );
}

const renameCopy = t("storagePanel.action.rename", { defaultValue: "Rename Repository" });
const removeCopy = t("storagePanel.action.remove", { defaultValue: "Remove from Lumilio" });
const locateCopy = t("storagePanel.action.reconnect", { defaultValue: "Reconnect" });

// R10: the menu renders from the Server's role-aware actions and never
// invents a protected or inapplicable command.
describe("Repository row actions", () => {
  it("offers one contextual action by what the row needs most", async () => {
    const scan = await render(row({}));
    await expect
      .element(scan.getByRole("button", { name: t("storagePanel.actionName.verify"), exact: true }))
      .toBeVisible();
    await scan.unmount();

    const missing = await render(row({ missingCount: 2 }));
    await expect
      .element(missing.getByRole("link", { name: t("storagePanel.action.reviewMissing") }))
      .toHaveAttribute("href", "/storage/repo-1/missing");
    await missing.unmount();

    const reconnect = await render(
      row({ state: "offline", actions: ["detach", "reconnect"], missingCount: 2 }),
    );
    await expect
      .element(
        reconnect.getByRole("button", {
          name: t("storagePanel.actionName.reconnect"),
          exact: true,
        }),
      )
      .toBeVisible();
    await reconnect.unmount();

    const scanning = await render(row({ state: "scanning" }));
    await expect
      .element(
        scanning.getByRole("button", {
          name: t("storagePanel.action.cancelVerification"),
          exact: true,
        }),
      )
      .toBeVisible();
  });

  it("shows no state badge for an available Repository", async () => {
    const screen = await render(row({}));
    await expect
      .element(screen.getByText(t("storagePanel.state.available"), { exact: true }))
      .not.toBeInTheDocument();
  });

  it("offers rename and remove only when the Server lists them", async () => {
    const items = await openMenu(row({}));
    expect(items).toContain(renameCopy);
    expect(items).toContain(removeCopy);
    expect(items).not.toContain(locateCopy);
  });

  it("never offers rename, remove, or reconnect for the protected Primary", async () => {
    const items = await openMenu(
      row({
        id: "primary",
        name: "Primary",
        role: "primary",
        actions: ["verify"],
        unavailableActions: [
          {
            action: "rename",
            blockers: ["primary_protected"],
            alternatives: ["default_configuration"],
          },
          {
            action: "detach",
            blockers: ["primary_protected"],
            alternatives: ["default_configuration"],
          },
          {
            action: "reconnect",
            blockers: ["primary_protected"],
            alternatives: ["default_configuration"],
          },
        ],
      }),
    );
    expect(items).not.toContain(renameCopy);
    expect(items).not.toContain(removeCopy);
    expect(items).not.toContain(locateCopy);
  });

  const offline = () =>
    row({
      state: "offline",
      actions: ["detach", "reconnect"],
      unavailableActions: [
        { action: "rename", blockers: ["repository_offline"], alternatives: [] },
      ],
    });

  it("offers the native reconnect entry for a positively unavailable Repository on a Desktop host", async () => {
    const items = await openMenu(offline(), true);
    expect(items).toContain(locateCopy);
    expect(items).toContain(removeCopy);
    expect(items).not.toContain(renameCopy);
  });

  it("offers no reconnect entry without a Desktop host even when the Server allows it", async () => {
    const items = await openMenu(offline(), false);
    expect(items).not.toContain(locateCopy);
    expect(items).toContain(removeCopy);
  });
});
