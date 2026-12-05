import { expect, test } from "vite-plus/test";
import { page, userEvent } from "vite-plus/test/browser";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import {
  lifecycleAuditEventFixture,
  storageDiagnosticFixture,
  storageLocationFixture,
  storageRepositoryFixture,
} from "@test/storage";
import { t } from "@test/i18n";
import { formatRelativeTime } from "@/components/ledger";
import { formatBytes } from "@/lib/utils/formatters";
import type { components } from "@/lib/http-commons/schema";
import type { StorageViewResponse } from "../../api/useStorageView";
import StoragePanel from "../../routes/StoragePanel";
import "@/styles/App.css";

const GIB = 1024 ** 3;

/**
 * Asserts on the text an element holds. Browser Mode's `toHaveTextContent` takes
 * a string only and then matches the whole text, so containment is polled here.
 */
const textOf = (locator: { element(): Element }) =>
  expect.poll(() => locator.element().textContent ?? "");

const storageViewFixture = {
  observed_at: "2026-09-19T00:00:00Z",
  capacity_groups: [
    {
      id: "cg-photos",
      grouping_known: true,
      capacity_known: true,
      total_bytes: 2000 * GIB,
      available_bytes: 700 * GIB,
    },
    {
      id: "cg-archive",
      grouping_known: true,
      capacity_known: true,
      total_bytes: 4000 * GIB,
      available_bytes: 1150 * GIB,
    },
    {
      id: "cg-unknown",
      grouping_known: false,
      capacity_known: false,
    },
  ],
  storage_locations: [
    storageLocationFixture({
      id: "loc-primary",
      name: "Default Storage",
      kind: "default",
      repository_count: 2,
      can_remove: false,
      actions: [],
      unavailable_actions: [
        {
          action: "reconnect",
          blockers: ["default_protected"],
          alternatives: ["default_configuration"],
        },
        {
          action: "detach",
          blockers: ["default_protected"],
          alternatives: ["default_configuration"],
        },
      ],
    }),
    storageLocationFixture({
      id: "loc-archive",
      name: "Archive Disk",
      kind: "external",
      repository_count: 2,
      can_remove: false,
      actions: [],
      unavailable_actions: [
        { action: "reconnect", blockers: ["original_available"], alternatives: [] },
        { action: "detach", blockers: ["registered_repositories"], alternatives: [] },
      ],
    }),
    storageLocationFixture({
      id: "loc-scratch",
      name: "Scratch Volume",
      kind: "external",
      repository_count: 0,
      can_remove: true,
      actions: ["detach"],
      unavailable_actions: [
        { action: "reconnect", blockers: ["original_available"], alternatives: [] },
      ],
    }),
  ],
  repositories: [
    storageRepositoryFixture({
      id: "repo-primary",
      name: "Primary Repository",
      role: "primary",
      storage_location_id: "loc-primary",
      capacity_group_id: "cg-photos",
      mount_path: "/Volumes/Photos",
      filesystem: "apfs",
      reachability: "active",
      activity: "idle",
      asset_count: 12_480,
      verification: { status: "completed" },
      actions: ["verify"],
      unavailable_actions: [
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
          blockers: ["primary_protected", "original_available"],
          alternatives: ["default_configuration"],
        },
      ],
    }),
    storageRepositoryFixture({
      id: "repo-family",
      name: "Family Archive",
      role: "regular",
      storage_location_id: "loc-primary",
      capacity_group_id: "cg-photos",
      trash_held_count: 2,
      trash_count: 14,
      trash_bytes: 4096,
      missing_count: 2,
      recovery_item_count: 3,
      mount_path: "/Volumes/Photos",
      filesystem: "apfs",
      reachability: "active",
      activity: "idle",
      asset_count: 8830,
      verification: { status: "completed" },
      actions: ["verify", "rename", "detach"],
      unavailable_actions: [{ action: "reconnect", blockers: ["original_available"] }],
    }),
    storageRepositoryFixture({
      id: "repo-2019",
      name: "Archive 2019",
      role: "regular",
      storage_location_id: "loc-archive",
      capacity_group_id: "cg-archive",
      mount_path: "/Volumes/Archive",
      filesystem: "ext4",
      reachability: "active",
      activity: "idle",
      asset_count: 24_910,
      verification: { status: "offline" },
      actions: ["verify", "rename", "detach"],
      unavailable_actions: [{ action: "reconnect", blockers: ["original_available"] }],
    }),
    storageRepositoryFixture({
      id: "repo-offline",
      name: "Client Projects",
      role: "regular",
      storage_location_id: "loc-archive",
      capacity_group_id: "cg-unknown",
      reachability: "offline",
      activity: "idle",
      asset_count: 3402,
      verification: { status: "completed" },
      actions: ["detach", "reconnect"],
      unavailable_actions: [
        { action: "verify", blockers: ["repository_offline"] },
        { action: "rename", blockers: ["repository_offline"] },
      ],
    }),
    storageRepositoryFixture({
      id: "repo-detached",
      name: "Detached Archive",
      role: "regular",
      storage_location_id: "",
      reachability: "identity_error",
      activity: "idle",
      asset_count: 640,
      verification: { status: "never" },
      actions: ["detach", "reconnect"],
      unavailable_actions: [
        { action: "verify", blockers: ["identity_problem"] },
        { action: "rename", blockers: ["identity_problem"] },
      ],
    }),
  ],
} satisfies StorageViewResponse;

const lastScan = new Date(Date.now() - 2 * 3600 * 1000).toISOString();

type DiagnosticItem = NonNullable<
  components["schemas"]["StorageDiagnosticsResponseDTO"]["items"]
>[number];

/** What the Server measured at each Storage Location's folder. */
const diagnosticsFixture: DiagnosticItem[] = [
  storageDiagnosticFixture({
    target_type: "storage_location",
    target_id: "loc-primary",
    path: "/data/storage",
    reachability: "active",
    capacity_known: true,
    total_bytes: 2000 * GIB,
    available_bytes: 700 * GIB,
    device: "dev-1",
  }),
  storageDiagnosticFixture({
    target_type: "storage_location",
    target_id: "loc-archive",
    path: "/Volumes/Archive",
    reachability: "active",
    capacity_known: true,
    total_bytes: 4000 * GIB,
    available_bytes: 1150 * GIB,
    device: "dev-2",
  }),
  storageDiagnosticFixture({
    target_type: "storage_location",
    target_id: "loc-scratch",
    path: "/Volumes/Scratch",
    reachability: "active",
    capacity_known: true,
    total_bytes: 500 * GIB,
    available_bytes: 400 * GIB,
    device: "dev-3",
  }),
];

const auditFixture: NonNullable<
  components["schemas"]["ListLifecycleAuditEventsResponseDTO"]["events"]
> = [
  lifecycleAuditEventFixture({
    event_id: "audit-1",
    occurred_at: "2026-09-19T00:00:00Z",
    action: "create_repository",
    target_type: "repository",
    target_id: "repo-family",
    actor: "web:user:1",
    result: "succeeded",
  }),
  lifecycleAuditEventFixture({
    event_id: "audit-2",
    occurred_at: "2026-09-18T00:00:00Z",
    action: "rename_repository",
    target_type: "repository",
    target_id: "repo-gone",
    actor: "web:user:1",
    result: "failed",
  }),
  lifecycleAuditEventFixture({
    event_id: "audit-3",
    occurred_at: "2026-09-17T00:00:00Z",
    action: "something_new",
    actor: "server",
    result: "succeeded",
  }),
];

/** A view with nothing wrong: every Repository available, every Location measured. */
const healthyView = {
  ...storageViewFixture,
  repositories: storageViewFixture.repositories
    .filter((repository) => repository.storage_location_id)
    .filter((repository) => repository.reachability === "active")
    .map((repository) => ({ ...repository, missing_count: 0 })),
} satisfies StorageViewResponse;

function mockStoragePanelApis() {
  worker.use(
    http.get("*/api/v1/storage/view", () => HttpResponse.json(storageViewFixture)),
    http.get("*/api/v1/storage/native-capability", () => HttpResponse.json({ available: false })),
    http.get("*/api/v1/storage/native-tasks", () => HttpResponse.json([])),
    http.get("*/api/v1/storage/diagnostics", () =>
      HttpResponse.json({ items: diagnosticsFixture }),
    ),
    http.get("*/api/v1/storage/repositories/:id/verifications/latest", ({ params }) =>
      params.id === "repo-family"
        ? HttpResponse.json({ operation_id: "op-last", status: "completed", finished_at: lastScan })
        : HttpResponse.json({}, { status: 404 }),
    ),
    http.get("*/api/v1/storage/audit", () => HttpResponse.json({ events: auditFixture })),
    http.get("*/api/v1/events/rebuild/status", () => HttpResponse.json({ pending: false })),
  );
}

async function renderPanel(width = 1280) {
  mockStoragePanelApis();
  await page.viewport(width, 1000);
  return renderWithProviders(<StoragePanel />);
}

test("opens with a sentence that says what needs the person, then the attention group", async () => {
  const screen = await renderPanel();

  await expect.element(screen.getByText("Family Archive", { exact: true }).first()).toBeVisible();
  const sentence = screen.getByRole("status").first();
  await textOf(sentence).toContain(t("storagePanel.status.repositoriesOffline", { count: 1 }));
  await textOf(sentence).toContain(t("storagePanel.status.assetsMissing", { count: 2 }));
  // The reachable half of the sentence is not said while a Repository is offline.
  await textOf(sentence).not.toContain(t("storagePanel.status.reachable"));
  await textOf(sentence).toContain(
    t("storagePanel.status.checked", {
      time: formatRelativeTime(new Date("2026-09-19T00:00:00Z"), "en"),
    }),
  );

  // Only what needs the person, each with its one contextual action.
  await expect
    .element(screen.getByRole("heading", { name: t("ledger.attention.label"), exact: true }))
    .toBeVisible();
  await expect
    .element(
      screen.getByText(t("storagePanel.attention.missing", { name: "Family Archive", count: 2 }), {
        exact: true,
      }),
    )
    .toBeVisible();
  await expect
    .element(
      screen.getByText(t("storagePanel.attention.offline", { name: "Client Projects" }), {
        exact: true,
      }),
    )
    .toBeVisible();
  await expect
    .element(screen.getByRole("link", { name: t("storagePanel.action.reviewMissing") }).first())
    .toHaveAttribute("href", "/storage/repo-family/missing");
});

test("a healthy page says so, with the free space of distinct storage", async () => {
  mockStoragePanelApis();
  worker.use(http.get("*/api/v1/storage/view", () => HttpResponse.json(healthyView)));
  await page.viewport(1280, 1000);
  const screen = await renderWithProviders(<StoragePanel />);

  await expect
    .element(
      screen.getByText(
        t("storagePanel.status.reachableWithFree", { free: formatBytes(2250 * GIB, 1) }),
        { exact: true },
      ),
    )
    .toBeVisible();
  expect(
    screen.getByRole("heading", { name: t("ledger.attention.label") }).elements(),
  ).toHaveLength(0);
});

test("free space is left out of the sentence while any Location is unmeasured", async () => {
  mockStoragePanelApis();
  worker.use(
    http.get("*/api/v1/storage/view", () => HttpResponse.json(healthyView)),
    http.get("*/api/v1/storage/diagnostics", () => HttpResponse.json({ items: [] })),
  );
  await page.viewport(1280, 1000);
  const screen = await renderWithProviders(<StoragePanel />);

  await expect
    .element(screen.getByText(t("storagePanel.status.reachable"), { exact: true }))
    .toBeVisible();
  // Nothing was measured: no bar is drawn and every figure slot is a dash.
  expect(screen.getByRole("progressbar").elements()).toHaveLength(0);
  expect(screen.getByText("—", { exact: true }).elements().length).toBeGreaterThanOrEqual(9);
});

test("each Storage Location shows its folder, a capacity bar, and Used, Free, Total", async () => {
  const screen = await renderPanel();

  await expect
    .element(screen.getByRole("heading", { name: t("productTerms.defaultStorageLocation") }))
    .toBeVisible();
  await expect.element(screen.getByText("/data/storage", { exact: true })).toBeVisible();
  await expect.element(screen.getByText("/Volumes/Archive", { exact: true })).toBeVisible();
  expect(screen.getByRole("progressbar").elements()).toHaveLength(3);

  await expect.element(screen.getByText(formatBytes(1300 * GIB, 1), { exact: true })).toBeVisible();
  await expect.element(screen.getByText(formatBytes(700 * GIB, 1), { exact: true })).toBeVisible();
  await expect.element(screen.getByText(formatBytes(2000 * GIB, 1), { exact: true })).toBeVisible();
  // One grammar: no tabs, no cards.
  expect(screen.getByRole("tablist").elements()).toHaveLength(0);
});

test("Repositories are rows: assets, last scan, a state badge only when not normal", async () => {
  const screen = await renderPanel();
  await expect.element(screen.getByText("Family Archive", { exact: true }).first()).toBeVisible();

  const columns = screen
    .getByRole("columnheader")
    .elements()
    .map((cell) => cell.textContent);
  expect(columns).toContain(t("storagePanel.column.assets"));
  expect(columns).toContain(t("storagePanel.column.lastScan"));

  // The last scan comes from the Repository's latest run; never-scanned reads "Never".
  await expect
    .element(screen.getByText(formatRelativeTime(new Date(lastScan), "en"), { exact: true }))
    .toBeVisible();
  await expect
    .element(screen.getByText(t("storagePanel.lastScan.never"), { exact: true }).first())
    .toBeVisible();

  // Offline is a state word; an available Repository carries none.
  await expect
    .element(screen.getByText(t("storagePanel.state.offline"), { exact: true }))
    .toBeVisible();
  expect(
    screen.getByText(t("storagePanel.state.available"), { exact: true }).elements(),
  ).toHaveLength(0);

  // Missing and trash counts appear only above zero, and link to their views.
  await expect
    .element(screen.getByRole("link", { name: `${t("assets.trash.title")} 14` }))
    .toHaveAttribute("href", "/storage/repo-family/trash");
  expect(
    screen.getByRole("link", { name: t("assets.trash.title"), exact: true }).elements(),
  ).toHaveLength(0);
});

test("an empty Storage Location states that nothing on disk is deleted", async () => {
  const screen = await renderPanel();

  await expect
    .element(
      screen.getByText(
        t("storagePanel.emptyLocationFacts", {
          defaultValue:
            "Registered Storage Location with no Repositories. Detaching removes the registration only; nothing on disk is deleted.",
        }),
        { exact: true },
      ),
    )
    .toBeVisible();
});

test("a Storage Location that cannot be removed explains why on the entry itself", async () => {
  const screen = await renderPanel();

  await screen
    .getByRole("button", {
      name: t("storagePanel.locationActions", {
        // The default Location renders under its canonical product term, not
        // the fixture's raw name.
        name: t("productTerms.defaultStorageLocation"),
      }),
      exact: true,
    })
    .click();

  // A withheld entry is inert and keeps the reason on its own second line.
  const reason = screen.getByText(t("storagePanel.removeBlocked"), { exact: true });
  await expect.element(reason).toBeVisible();
  const entry = reason.element().closest('[role="menuitem"]');
  expect(entry?.getAttribute("aria-disabled")).toBe("true");
  expect(entry?.textContent).toContain(t("storagePanel.action.removeLocation"));
});

test("the page header overflow menu holds the secondary and maintenance actions", async () => {
  const rebuilt: string[] = [];
  mockStoragePanelApis();
  await page.viewport(1280, 1000);
  const screen = await renderWithProviders(
    <StoragePanel
      maintenance={{
        rebuildEvents: () => rebuilt.push("events"),
        rebuildPeople: () => rebuilt.push("people"),
        isRebuildingEvents: false,
        isRebuildingPeople: false,
      }}
    />,
  );
  await expect.element(screen.getByText("Family Archive", { exact: true }).first()).toBeVisible();

  // Add Repository is the page's one ink action, rightmost.
  const add = screen.getByRole("button", {
    name: t("storagePanel.action.addRepository"),
    exact: true,
  });
  await expect.element(add.first()).toBeVisible();

  await screen.getByRole("button", { name: t("storagePanel.moreActions"), exact: true }).click();
  const items = [...document.querySelectorAll('[role="menuitem"]')].map((item) =>
    item.textContent?.trim(),
  );
  expect(items).toEqual(
    expect.arrayContaining([
      t("manage.repositories.openExisting"),
      t("storagePanel.authorize"),
      t("storagePanel.action.supportBundle"),
      t("manage.repositories.rebuildEvents"),
      t("manage.repositories.rebuildPeople"),
    ]),
  );
  await screen
    .getByRole("menuitem", { name: t("manage.repositories.rebuildEvents"), exact: true })
    .click();
  expect(rebuilt).toEqual(["events"]);
});

test("Activity is written as sentences, never as action codes or actor identifiers", async () => {
  const screen = await renderPanel();

  await expect
    .element(screen.getByRole("heading", { name: t("storagePanel.activity.label"), exact: true }))
    .toBeVisible();
  // The object is named while it is still registered.
  await expect
    .element(
      screen.getByText(t("storagePanel.activity.createRepository", { name: "Family Archive" }), {
        exact: true,
      }),
    )
    .toBeVisible();
  // A removed object is left out of the sentence, and a failure is a state word.
  await expect
    .element(screen.getByText(t("storagePanel.activity.renameRepositoryPlain"), { exact: true }))
    .toBeVisible();
  await expect
    .element(screen.getByText(t("storagePanel.activity.failed"), { exact: true }))
    .toBeVisible();
  // An action the Web does not know reads as a generic sentence.
  await expect
    .element(screen.getByText(t("storagePanel.activity.unknown"), { exact: true }))
    .toBeVisible();
  for (const raw of ["create_repository", "web:user:1", "something_new"]) {
    expect(screen.getByText(raw, { exact: false }).elements()).toHaveLength(0);
  }
});

test("Activity has loading-free empty and error states", async () => {
  mockStoragePanelApis();
  worker.use(http.get("*/api/v1/storage/audit", () => HttpResponse.json({ events: [] })));
  await page.viewport(1280, 1000);
  const empty = await renderWithProviders(<StoragePanel />);
  await expect
    .element(empty.getByText(t("storagePanel.audit.empty"), { exact: true }))
    .toBeVisible();
  await empty.unmount();

  worker.use(http.get("*/api/v1/storage/audit", () => HttpResponse.json({}, { status: 500 })));
  const failed = await renderWithProviders(<StoragePanel />);
  await expect
    .element(failed.getByText(t("storagePanel.audit.loadFailed"), { exact: true }))
    .toBeVisible();
  await expect
    .element(failed.getByRole("button", { name: t("common.retry") }).first())
    .toBeVisible();
});

test("a failed Storage view says so and offers a retry", async () => {
  mockStoragePanelApis();
  worker.use(http.get("*/api/v1/storage/view", () => HttpResponse.json({}, { status: 500 })));
  await page.viewport(1280, 1000);
  const screen = await renderWithProviders(<StoragePanel />);

  await expect
    .element(screen.getByText(t("storagePanel.status.unknown"), { exact: true }))
    .toBeVisible();
  await expect
    .element(screen.getByText(t("storagePanel.loadFailed"), { exact: true }))
    .toBeVisible();
});

test("Repositories without a registered Storage Location are listed separately", async () => {
  const screen = await renderPanel();

  await expect
    .element(
      screen.getByRole("heading", {
        name: t("storagePanel.unlinked.title", {
          defaultValue: "Repositories without a Storage Location",
        }),
      }),
    )
    .toBeVisible();
  await expect.element(screen.getByText("Detached Archive", { exact: true })).toBeVisible();
  // The state badge resolves its copy through the camelCase locale key, not the
  // raw snake_case enum value.
  await expect
    .element(
      screen.getByText(
        t("storagePanel.state.identityError", { defaultValue: "Identity mismatch" }),
        {
          exact: true,
        },
      ),
    )
    .toBeVisible();
});

test("row commands follow the Repository: the primary offers no removal", async () => {
  const screen = await renderPanel();

  await expect.element(screen.getByText("Family Archive", { exact: true }).first()).toBeVisible();
  const removeCopy = t("storagePanel.action.remove", { defaultValue: "Remove from Lumilio" });
  const openMenu = (name: string) =>
    screen.getByRole("button", {
      name: t("storagePanel.actionsFor", { defaultValue: "Actions for {{name}}", name }),
      exact: true,
    });

  // The Primary is protected by the Server's role-aware policy: its menu
  // offers neither Rename nor Remove, only what the Server lists.
  const renameCopy = t("storagePanel.action.rename", { defaultValue: "Rename Repository" });
  await openMenu("Primary Repository").click();
  await expect
    .element(
      screen.getByRole("menuitem", {
        name: t("storagePanel.action.scan", { defaultValue: "Scan now" }),
        exact: true,
      }),
    )
    .toBeVisible();
  const primaryItems = [...document.querySelectorAll('[role="menuitem"]')].map((b) =>
    b.textContent?.trim(),
  );
  expect(primaryItems).not.toContain(removeCopy);
  expect(primaryItems).not.toContain(renameCopy);
  await userEvent.keyboard("{Escape}");

  await openMenu("Family Archive").click();
  await expect
    .element(screen.getByRole("menuitem", { name: renameCopy, exact: true }))
    .toBeVisible();
  await expect
    .element(screen.getByRole("menuitem", { name: removeCopy, exact: true }))
    .toBeVisible();
});

test("scanning from the visible action or the row menu queues a scan for that Repository", async () => {
  const scanned: string[] = [];
  worker.use(
    http.post("*/api/v1/storage/repositories/:id/verifications", ({ params }) => {
      scanned.push(String(params.id));
      return HttpResponse.json({ operation_id: "op-1", coalesced: false });
    }),
  );
  const screen = await renderPanel();

  // The Primary has nothing else to do, so its visible action is Scan.
  await expect
    .element(screen.getByText("Primary Repository", { exact: true }).first())
    .toBeVisible();
  await screen
    .getByRole("button", { name: t("storagePanel.actionName.verify"), exact: true })
    .first()
    .click();
  await expect.poll(() => scanned).toEqual(["repo-primary"]);

  await screen
    .getByRole("button", {
      name: t("storagePanel.actionsFor", {
        defaultValue: "Actions for {{name}}",
        name: "Family Archive",
      }),
      exact: true,
    })
    .click();
  await screen
    .getByRole("menuitem", {
      name: t("storagePanel.action.scan", { defaultValue: "Scan now" }),
      exact: true,
    })
    .click();

  await expect.poll(() => scanned).toEqual(["repo-primary", "repo-family"]);
});

test("Details opens one Repository's facts in a dialog", async () => {
  const screen = await renderPanel();
  await expect.element(screen.getByText("Family Archive", { exact: true }).first()).toBeVisible();

  await screen
    .getByRole("button", {
      name: t("storagePanel.actionsFor", { name: "Family Archive" }),
      exact: true,
    })
    .click();
  await screen
    .getByRole("menuitem", { name: t("storagePanel.action.details"), exact: true })
    .click();

  const dialog = screen.getByRole("dialog");
  await expect.element(dialog).toBeVisible();
  await expect.element(dialog.getByText("/Volumes/Photos", { exact: true })).toBeVisible();
  await expect
    .element(
      dialog.getByText(
        t("storagePanel.capacityValue", {
          available: formatBytes(700 * GIB),
          total: formatBytes(2000 * GIB),
        }),
        { exact: true },
      ),
    )
    .toBeVisible();
  // Held trash and awaiting recovery files are counted here.
  await expect.element(dialog.getByText(t("storagePanel.inspector.trashHeld"))).toBeVisible();
  await textOf(dialog).toContain(t("storagePanel.inspector.recoveryItems", { count: 3 }));
});

test("removing missing items names the Repository and the consequence before it acts", async () => {
  let body: unknown;
  worker.use(
    http.post("*/api/v1/assets/remove-missing", async ({ request }) => {
      body = await request.json();
      return HttpResponse.json({});
    }),
  );
  const screen = await renderPanel();
  await expect.element(screen.getByText("Family Archive", { exact: true }).first()).toBeVisible();

  await screen
    .getByRole("button", {
      name: t("storagePanel.actionsFor", { name: "Family Archive" }),
      exact: true,
    })
    .click();
  await screen.getByRole("menuitem", { name: t("assets.lifecycle.removeMissing") }).click();

  const dialog = screen.getByRole("alertdialog");
  await textOf(dialog).toContain(
    t("storagePanel.lifecycle.removeMissingTitle", { name: "Family Archive" }),
  );
  await textOf(dialog).toContain(t("assets.lifecycle.missingWarning"));
  expect(body).toBeUndefined();
  await dialog
    .getByRole("button", {
      name: t("storagePanel.lifecycle.removeMissingConfirm", { name: "Family Archive" }),
      exact: true,
    })
    .click();
  await expect.poll(() => body).toEqual({ repository_id: "repo-family", confirm: true });
});

// R1 of the storage refactor (.agents/decisions/2026-10-26-storage-command-boundary.md): in Desktop
// (native host available, no server candidates) a create on a removable
// non-default Storage Location reaches the risk review, is refused until the
// risks are acknowledged against the review's token, and then registers the
// selected child. Rendered through the real StoragePanel composition.
test("Desktop create on a removable external Storage Location reviews, acknowledges, and creates", async () => {
  mockStoragePanelApis();
  const assessments: unknown[] = [];
  let created: unknown;
  worker.use(
    http.get("*/api/v1/storage/native-capability", () => HttpResponse.json({ available: true })),
    http.post("*/api/v1/storage/assessments", async ({ request }) => {
      const body = (await request.json()) as Record<string, unknown>;
      assessments.push(body);
      return HttpResponse.json({
        token: "v1.archive-disk",
        intent: "create_repository",
        storage_location_id: body.storage_location_id,
        storage_location_kind: "external",
        directory_name: body.directory_name,
        support: "supported",
        risks: ["removable_storage", "non_default_location"],
        can_create: true,
        marker_state: "absent",
      });
    }),
    http.post("*/api/v1/storage/repositories", async ({ request }) => {
      created = await request.json();
      return HttpResponse.json({
        repository: {
          id: "repo-travel",
          name: "Travel 2026",
          path: "/Volumes/Archive/Travel 2026",
          role: "regular",
          is_primary: false,
          storage_strategy: "date",
          local_settings: { handle_duplicate_filenames: "rename" },
        },
        acknowledged_risks: ["removable_storage", "non_default_location"],
      });
    }),
  );
  await page.viewport(1280, 1000);
  const screen = await renderWithProviders(<StoragePanel />);

  await screen
    .getByRole("button", { name: t("storagePanel.action.addRepository"), exact: true })
    .click();
  await screen
    .getByLabelText(t("manage.repositories.createNameLabel"), { exact: true })
    .fill("Travel 2026");
  await screen.getByRole("button", { name: t("common.next"), exact: true }).click();
  // Choose the removable external Location instead of the preselected default.
  await screen.getByRole("radio", { name: "Archive Disk" }).click();
  await screen.getByRole("button", { name: t("common.next"), exact: true }).click();
  await screen.getByRole("button", { name: t("common.next"), exact: true }).click();

  await expect
    .poll(() => assessments)
    .toEqual([
      {
        intent: "create_repository",
        storage_location_id: "loc-archive",
        directory_name: "Travel 2026",
      },
    ]);
  await expect
    .element(screen.getByText(t("manage.repositories.risks.removableStorage"), { exact: true }))
    .toBeVisible();
  const submit = screen.getByRole("button", {
    name: t("manage.repositories.createSubmit"),
    exact: true,
  });
  await expect.element(submit).toBeDisabled();
  await screen
    .getByText(t("manage.repositories.createRiskConfirmationTitle"), { exact: true })
    .click();
  await expect.element(submit).toBeEnabled();
  await submit.click();

  await expect
    .poll(() => created)
    .toEqual({
      name: "Travel 2026",
      directory_name: "Travel 2026",
      storage_location_id: "loc-archive",
      storage_strategy: "date",
      assessment_token: "v1.archive-disk",
      acknowledged_risks: ["removable_storage", "non_default_location"],
    });
});

// The create handoff of R9: a create that finds an existing Repository hands
// the user to Open Existing with the folder retained, instead of a toast.
test("a create conflict continues in Open Existing with the folder highlighted", async () => {
  mockStoragePanelApis();
  worker.use(
    http.post("*/api/v1/storage/assessments", async ({ request }) => {
      const body = (await request.json()) as Record<string, unknown>;
      return HttpResponse.json({
        token: "v1.default",
        intent: "create_repository",
        storage_location_id: body.storage_location_id,
        storage_location_kind: "default",
        directory_name: body.directory_name,
        support: "supported",
        risks: [],
        can_create: true,
        marker_state: "absent",
      });
    }),
    http.post("*/api/v1/storage/repositories", () =>
      HttpResponse.json(
        {
          type: "https://lumilio.org/problems/repository/conflict",
          status: 409,
          instance: "urn:lumilio:problem:0123456789abcdef0123456789abcdef",
          conflict_type: "existing_repository_found",
          repository_id: "2f77ed88-8049-4b85-b060-65efb89565de",
          actions: ["open"],
        },
        { status: 409, headers: { "Content-Type": "application/problem+json" } },
      ),
    ),
    http.get("*/api/v1/storage/candidates", () =>
      HttpResponse.json({
        candidates: [
          {
            directory_name: "Old Archive",
            name: "Old Archive",
            classification: "existing_repository",
            can_open: true,
            can_create: false,
          },
        ],
      }),
    ),
  );
  await page.viewport(1280, 1000);
  const screen = await renderWithProviders(<StoragePanel />);

  await screen
    .getByRole("button", { name: t("storagePanel.action.addRepository"), exact: true })
    .click();
  await screen
    .getByLabelText(t("manage.repositories.createNameLabel"), { exact: true })
    .fill("Old Archive");
  for (let step = 0; step < 3; step += 1) {
    await screen.getByRole("button", { name: t("common.next"), exact: true }).click();
  }
  const submit = screen.getByRole("button", {
    name: t("manage.repositories.createSubmit"),
    exact: true,
  });
  await expect.element(submit).toBeEnabled();
  await submit.click();

  await expect
    .element(screen.getByRole("heading", { name: t("manage.repositories.candidates.title") }))
    .toBeVisible();
  await expect
    .element(screen.getByText(t("manage.repositories.candidates.found"), { exact: true }))
    .toBeVisible();
  await expect.element(screen.getByText("Old Archive", { exact: true }).first()).toBeVisible();
});

type HostActionTask = Record<string, unknown>;

/**
 * The native host-action harness: the Desktop and Server replaced by one
 * mutable task whose status the GET poll reports, with every create and
 * resolve request recorded. `kind` and `status` drive the modal exactly as
 * the durable task does in production.
 */
function mockNativeTask(initial: HostActionTask) {
  let task: HostActionTask = { ...initial };
  const created: { idempotencyKey: string | null; body: HostActionTask }[] = [];
  const resolved: HostActionTask[] = [];
  const now = "2026-10-18T00:00:00Z";
  const base = {
    id: "task-1",
    request_id: "request-1",
    actor: "web:user:1",
    expires_at: "2026-10-18T00:10:00Z",
    created_at: now,
    updated_at: now,
  };
  worker.use(
    http.get("*/api/v1/storage/native-capability", () => HttpResponse.json({ available: true })),
    http.post("*/api/v1/storage/native-tasks", async ({ request }) => {
      const body = (await request.json()) as HostActionTask;
      created.push({ idempotencyKey: request.headers.get("Idempotency-Key"), body });
      return HttpResponse.json({ ...base, kind: body.kind, status: "pending" });
    }),
    http.get("*/api/v1/storage/native-tasks/:id", () => HttpResponse.json({ ...base, ...task })),
    http.post("*/api/v1/storage/native-tasks/:id/resolve", async ({ request }) => {
      resolved.push((await request.json()) as HostActionTask);
      task = { ...task, status: "succeeded", result: { name: "Archive Disk" } };
      return HttpResponse.json({ ...base, ...task });
    }),
  );
  return {
    created,
    resolved,
    set(next: HostActionTask) {
      task = { ...task, ...next };
    },
  };
}

async function sendAuthorizeRequest(screen: Awaited<ReturnType<typeof renderPanel>>, name: string) {
  await screen
    .getByRole("button", {
      name: t("storagePanel.moreActions", { defaultValue: "More storage actions" }),
      exact: true,
    })
    .click();
  await screen.getByRole("menuitem", { name: t("storagePanel.authorize"), exact: true }).click();
  await screen
    .getByLabelText(t("manage.repositories.hostAction.locationName"), { exact: true })
    .fill(name);
  await screen
    .getByRole("button", { name: t("manage.repositories.hostAction.send"), exact: true })
    .click();
}

// R9 task outcomes (P3b): a folder Desktop chose on a removable disk stops at
// the shared risk review in the Web. The review renders the Server's risk
// codes, the confirm is disabled until they are acknowledged, and the
// acknowledgement is sent by code, like the create review.
test("a native folder on a removable disk is reviewed and acknowledged by risk code", async () => {
  mockStoragePanelApis();
  const native = mockNativeTask({
    kind: "authorize_storage_location",
    status: "needs_decision",
    result: {
      conflict: {
        type: "storage_risk",
        allowed_resolutions: ["confirm_risk"],
        risk_warnings: ["removable_storage", "non_default_location"],
      },
    },
  });
  await page.viewport(1280, 1000);
  const screen = await renderWithProviders(<StoragePanel />);
  await expect.element(screen.getByText("Family Archive", { exact: true })).toBeVisible();

  await sendAuthorizeRequest(screen, "Archive Disk");

  await expect
    .element(screen.getByText(t("manage.repositories.risks.removableStorage"), { exact: true }))
    .toBeVisible();
  await expect
    .element(screen.getByText(t("manage.repositories.risks.nonDefaultLocation"), { exact: true }))
    .toBeVisible();
  const confirm = screen.getByRole("button", {
    name: t("manage.repositories.hostAction.confirmRisk"),
    exact: true,
  });
  await expect.element(confirm).toBeDisabled();
  await screen
    .getByText(t("manage.repositories.createRiskConfirmationTitle"), { exact: true })
    .click();
  await expect.element(confirm).toBeEnabled();
  await confirm.click();

  await expect
    .poll(() => native.resolved)
    .toEqual([
      {
        resolution: "confirm_risk",
        acknowledged_risks: ["removable_storage", "non_default_location"],
      },
    ]);
  await expect
    .element(screen.getByText(t("manage.repositories.hostAction.completed"), { exact: true }))
    .toBeVisible();
  expect(native.created[0]?.body).toMatchObject({
    kind: "authorize_storage_location",
    name: "Archive Disk",
  });
});

// An expired request is a normal outcome: the modal says so, keeps the form,
// and the restart sends a new request under a new idempotency key.
test("an expired Desktop request keeps the form and can be sent again", async () => {
  mockStoragePanelApis();
  const native = mockNativeTask({
    kind: "authorize_storage_location",
    status: "expired",
    problem: {
      type: "https://lumilio.org/problems/storage/host-action-expired",
      instance: "urn:lumilio:problem:0123456789abcdef0123456789abcdef",
      retryable: true,
    },
  });
  await page.viewport(1280, 1000);
  const screen = await renderWithProviders(<StoragePanel />);
  await expect.element(screen.getByText("Family Archive", { exact: true })).toBeVisible();

  await sendAuthorizeRequest(screen, "Archive Disk");

  await expect
    .element(screen.getByText(t("manage.repositories.hostAction.expired"), { exact: true }))
    .toBeVisible();
  // An expired request is a finished outcome, not an error: no alert is raised.
  expect(screen.getByRole("alert").elements()).toHaveLength(0);
  await screen
    .getByRole("button", { name: t("manage.repositories.hostAction.sendAgain"), exact: true })
    .click();

  const nameField = screen.getByLabelText(t("manage.repositories.hostAction.locationName"), {
    exact: true,
  });
  await expect.element(nameField).toHaveValue("Archive Disk");
  native.set({ status: "pending", problem: undefined });
  await screen
    .getByRole("button", { name: t("manage.repositories.hostAction.send"), exact: true })
    .click();

  await expect.poll(() => native.created.length).toBe(2);
  expect(native.created[1]?.idempotencyKey).toBeTruthy();
  expect(native.created[1]?.idempotencyKey).not.toBe(native.created[0]?.idempotencyKey);
  expect(native.created[1]?.body).toMatchObject({ name: "Archive Disk" });
});

// A reconnect the role-aware policy withholds reaches the Web with its
// blockers, rendered by the same presenter as the HTTP command, not as a
// generic Desktop failure.
test("a withheld native reconnect shows the policy blocker, not a generic failure", async () => {
  mockStoragePanelApis();
  mockNativeTask({
    kind: "locate_repository",
    repository_id: "repo-offline",
    status: "failed",
    problem: {
      type: "https://lumilio.org/problems/storage/action-unavailable",
      instance: "urn:lumilio:problem:0123456789abcdef0123456789abcdef",
      retryable: false,
    },
    refusal: {
      action: "reconnect",
      blockers: ["repository_busy"],
      alternatives: ["wait_for_idle"],
    },
  });
  await page.viewport(1280, 1000);
  const screen = await renderWithProviders(<StoragePanel />);
  await expect.element(screen.getByText("Client Projects", { exact: true })).toBeVisible();

  await screen
    .getByRole("button", {
      name: t("storagePanel.actionsFor", {
        defaultValue: "Actions for {{name}}",
        name: "Client Projects",
      }),
      exact: true,
    })
    .click();
  await screen
    .getByRole("menuitem", { name: t("storagePanel.action.reconnect"), exact: true })
    .click();
  await screen
    .getByRole("button", { name: t("manage.repositories.hostAction.send"), exact: true })
    .click();

  await expect
    .element(
      screen.getByText(t("apiErrors.storage.actionUnavailable.repositoryBusy"), { exact: true }),
    )
    .toBeVisible();
  await expect
    .element(
      screen.getByRole("button", {
        name: t("manage.repositories.hostAction.sendAgain"),
        exact: true,
      }),
    )
    .toBeVisible();
});

// R9: an external Storage Location on a Desktop host carries its direct
// Reconnect entry. While the Server withholds it the entry is disabled and
// carries the Server's reason, so the prerequisite is visible; the Default
// Storage Location never offers it.
test("a withheld Storage Location Reconnect shows the Server's reason on the entry", async () => {
  mockStoragePanelApis();
  mockNativeTask({ kind: "locate_storage_location", status: "pending" });
  await page.viewport(1280, 1000);
  const screen = await renderWithProviders(<StoragePanel />);
  await expect.element(screen.getByText("Family Archive", { exact: true })).toBeVisible();

  await screen
    .getByRole("button", {
      name: t("storagePanel.locationActions", {
        defaultValue: "Actions for {{name}}",
        name: "Archive Disk",
      }),
      exact: true,
    })
    .click();
  const reason = screen.getByText(t("apiErrors.storage.actionUnavailable.originalAvailable"), {
    exact: true,
  });
  await expect.element(reason).toBeVisible();
  const entry = reason.element().closest('[role="menuitem"]');
  expect(entry?.getAttribute("aria-disabled")).toBe("true");
  expect(entry?.textContent).toContain(t("storagePanel.action.reconnectLocation"));
  await userEvent.keyboard("{Escape}");

  await screen
    .getByRole("button", {
      name: t("storagePanel.locationActions", {
        defaultValue: "Actions for {{name}}",
        name: t("productTerms.defaultStorageLocation"),
      }),
      exact: true,
    })
    .click();
  // The Default Storage Location is protected: it offers no Reconnect at all.
  await expect
    .element(screen.getByText(t("storagePanel.removeBlocked"), { exact: true }))
    .toBeVisible();
  expect(
    screen.getByText(t("storagePanel.action.reconnectLocation"), { exact: true }).elements(),
  ).toHaveLength(0);
});

// R9: when the Server reports the Location's original as positively
// unavailable, the entry is live and starts a locate_storage_location task
// for exactly that Location, with the Reconnect wording on the request.
test("an unavailable external Storage Location reconnects through a native Location task", async () => {
  mockStoragePanelApis();
  worker.use(
    http.get("*/api/v1/storage/view", () =>
      HttpResponse.json({
        ...storageViewFixture,
        storage_locations: storageViewFixture.storage_locations.map((location) =>
          location.id === "loc-archive"
            ? {
                ...location,
                actions: ["reconnect"],
                unavailable_actions: [
                  { action: "detach", blockers: ["registered_repositories"], alternatives: [] },
                ],
              }
            : location,
        ),
      }),
    ),
  );
  const native = mockNativeTask({ kind: "locate_storage_location", status: "pending" });
  await page.viewport(1280, 1000);
  const screen = await renderWithProviders(<StoragePanel />);
  await expect.element(screen.getByText("Family Archive", { exact: true })).toBeVisible();

  await screen
    .getByRole("button", {
      name: t("storagePanel.locationActions", {
        defaultValue: "Actions for {{name}}",
        name: "Archive Disk",
      }),
      exact: true,
    })
    .click();
  const reconnect = screen.getByRole("menuitem", {
    name: t("storagePanel.action.reconnectLocation", {
      defaultValue: "Reconnect Storage Location",
    }),
    exact: true,
  });
  await expect.element(reconnect).toBeEnabled();
  await reconnect.click();
  await expect
    .element(
      screen.getByRole("heading", {
        name: t("manage.repositories.hostAction.locateLocation"),
        exact: true,
      }),
    )
    .toBeVisible();
  await screen
    .getByRole("button", { name: t("manage.repositories.hostAction.send"), exact: true })
    .click();
  await expect.poll(() => native.created.length).toBe(1);
  expect(native.created[0]?.body).toMatchObject({
    kind: "locate_storage_location",
    storage_location_id: "loc-archive",
  });
});

type RecoveryResponse = components["schemas"]["RepositoryRecoveryDTO"];
type RecoveryItem = components["schemas"]["RepositoryRecoveryItemDTO"];

const stagingItem = {
  id: "11111111-1111-4111-8111-111111111111",
  receipt_id: "22222222-2222-4222-8222-222222222222",
  class: "staging",
  path: ".lumilio/work/uploads/55555555-5555-4555-8555-555555555555/abandoned.part",
  size: 27,
  disposition: "moved",
  present: true,
  actions: ["export", "delete"],
} satisfies RecoveryItem;

const studioItem = {
  id: "33333333-3333-4333-8333-333333333333",
  receipt_id: "22222222-2222-4222-8222-222222222222",
  class: "studio",
  path: ".lumilio/user/studio/old.lumilio-sidecar",
  size: 310,
  disposition: "reassociated",
  present: true,
  actions: [],
  resolved_asset_id: "44444444-4444-4444-8444-444444444444",
} satisfies RecoveryItem;

function recoveryFixture(deleted: string[]): RecoveryResponse {
  return {
    repository_id: "repo-family",
    receipts: [
      {
        id: "22222222-2222-4222-8222-222222222222",
        event: "open",
        recorded_at: "2026-10-18T10:00:00Z",
        actor: "web:user:1",
        trash_files: 2,
        trash_bytes: 4096,
        asset_sidecar_files: 0,
        log_files: 2,
        derived_files: 0,
      },
    ],
    items: [
      deleted.includes(stagingItem.id)
        ? { ...stagingItem, disposition: "deleted", present: false, actions: [] }
        : stagingItem,
      studioItem,
    ],
    trash: { held_count: 2, held_bytes: 4096 },
    unreadable_receipts: [],
  };
}

// P4 / R4 Web flow: the recovery inventory is reachable from the row, names
// each preserved file with its class and what became of it, exports one
// without changing it, and deletes one only after an explicit confirmation
// that the inventory then records. A reassociated Studio record offers no
// destructive action.
test("the recovery inventory exports and deletes preserved files explicitly", async () => {
  const deleted: string[] = [];
  const exported: string[] = [];
  worker.use(
    http.get("*/api/v1/storage/repositories/:id/recovery", () =>
      HttpResponse.json(recoveryFixture(deleted)),
    ),
    http.get("*/api/v1/storage/repositories/:id/recovery/items/:item/content", ({ params }) => {
      exported.push(String(params.item));
      return new HttpResponse("uncommitted incoming bytes\n", {
        headers: { "Content-Type": "application/octet-stream" },
      });
    }),
    http.delete("*/api/v1/storage/repositories/:id/recovery/items/:item", ({ params }) => {
      deleted.push(String(params.item));
      return HttpResponse.json({
        ...stagingItem,
        disposition: "deleted",
        present: false,
        actions: [],
      });
    }),
  );
  const downloads: string[] = [];
  const captureDownload = (event: MouseEvent) => {
    if (!(event.target instanceof HTMLAnchorElement) || !event.target.download) return;
    event.preventDefault();
    downloads.push(event.target.download);
  };
  document.addEventListener("click", captureDownload);
  try {
    const screen = await renderPanel();
    await expect.element(screen.getByText("Family Archive", { exact: true })).toBeVisible();
    await screen
      .getByRole("button", {
        name: t("storagePanel.actionsFor", {
          defaultValue: "Actions for {{name}}",
          name: "Family Archive",
        }),
        exact: true,
      })
      .click();
    await screen
      .getByRole("menuitem", { name: t("storagePanel.action.recovery"), exact: true })
      .click();

    await expect
      .element(screen.getByRole("heading", { name: t("storagePanel.recovery.title"), exact: true }))
      .toBeVisible();
    await expect.element(screen.getByText("abandoned.part", { exact: true })).toBeVisible();
    await expect
      .element(screen.getByText(t("storagePanel.recovery.disposition.moved"), { exact: false }))
      .toBeVisible();
    await expect
      .element(
        screen.getByText(t("storagePanel.recovery.disposition.reassociated"), { exact: false }),
      )
      .toBeVisible();
    await expect
      .element(
        screen.getByRole("link", {
          name: t("storagePanel.recovery.heldTrashValue", { count: 2 }),
          exact: true,
        }),
      )
      .toBeVisible();
    // The reassociated Studio record is live state: no delete, no export.
    await expect
      .element(
        screen.getByRole("button", {
          name: t("storagePanel.recovery.deleteItem", { name: "old.lumilio-sidecar" }),
          exact: true,
        }),
      )
      .not.toBeInTheDocument();

    await screen
      .getByRole("button", {
        name: t("storagePanel.recovery.exportItem", { name: "abandoned.part" }),
        exact: true,
      })
      .click();
    await expect.poll(() => exported).toEqual([stagingItem.id]);
    await expect.poll(() => downloads).toEqual(["abandoned.part"]);
    expect(deleted).toEqual([]);

    // Delete is a rare, destructive action: it sits in the row's menu and asks
    // once, naming the file and saying it cannot be undone.
    await screen
      .getByRole("button", {
        name: t("storagePanel.actionsFor", { name: "abandoned.part" }),
        exact: true,
      })
      .click();
    await screen
      .getByRole("menuitem", {
        name: t("storagePanel.recovery.deleteItem", { name: "abandoned.part" }),
        exact: true,
      })
      .click();
    const confirmation = screen.getByRole("alertdialog");
    await textOf(confirmation).toContain(
      t("storagePanel.recovery.deleteTitle", { name: "abandoned.part" }),
    );
    await textOf(confirmation).toContain(t("storagePanel.recovery.deleteWarning"));
    expect(deleted).toEqual([]);
    await confirmation
      .getByRole("button", {
        name: t("storagePanel.recovery.confirmDelete", { name: "abandoned.part" }),
        exact: true,
      })
      .click();
    await expect.poll(() => deleted).toEqual([stagingItem.id]);
    await expect
      .element(
        screen.getByRole("cell", {
          name: t("storagePanel.recovery.disposition.deleted"),
          exact: true,
        }),
      )
      .toBeVisible();
    await expect
      .element(
        screen.getByRole("button", {
          name: t("storagePanel.recovery.exportItem", { name: "abandoned.part" }),
          exact: true,
        }),
      )
      .not.toBeInTheDocument();
  } finally {
    document.removeEventListener("click", captureDownload);
  }
});
