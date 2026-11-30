import "@/styles/App.css";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { describe, expect, it } from "vite-plus/test";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import Duplicates from "../utilities/DuplicatesFlow";

function renderDuplicates() {
  return renderWithProviders(
    <MemoryRouter initialEntries={["/collections/utilities/duplicates"]}>
      <Routes>
        <Route path="/collections/utilities/duplicates" element={<Duplicates />} />
      </Routes>
    </MemoryRouter>,
    { router: false },
  );
}

const group = {
  group_id: "g1",
  method: "exact",
  status: "pending",
  asset_count: 2,
  assets: [
    {
      file_size: 4_194_304,
      role: "candidate",
      asset: {
        asset_id: "a1",
        original_filename: "IMG_0001.jpg",
        width: 4000,
        height: 3000,
        mime_type: "image/jpeg",
        taken_time: "2026-02-09T08:30:00Z",
      },
    },
    {
      file_size: 1_048_576,
      role: "candidate",
      asset: {
        asset_id: "a2",
        original_filename: "IMG_0001 copy.jpg",
        width: 2000,
        height: 1500,
        mime_type: "image/jpeg",
        taken_time: "2026-02-09T08:30:00Z",
      },
    },
  ],
};

function serve(groups: object[], summary: object) {
  worker.use(
    http.get("*/api/v1/duplicates/summary", () => HttpResponse.json(summary)),
    http.get("*/api/v1/duplicates/groups", () =>
      HttpResponse.json({ groups, limit: 20, offset: 0, total: groups.length }),
    ),
    http.get("*/api/v1/assets/:id/thumbnail", () => new HttpResponse(null, { status: 404 })),
  );
}

describe("Duplicates", () => {
  it("says that nothing was found when there are no sets", async () => {
    serve([], { pending_groups: 0, last_detected_at: "2026-02-09T08:30:00Z" });
    const screen = await renderDuplicates();
    await expect
      .element(screen.getByRole("heading", { name: t("duplicates.emptyTitle") }))
      .toBeVisible();
  });

  it("states the true totals in one sentence above the sets", async () => {
    serve([group], { pending_groups: 1, recoverable_bytes: 3_145_728 });
    const screen = await renderDuplicates();
    await expect
      .element(screen.getByText(t("duplicates.sentence.free", { count: 1, size: "3 MB" })))
      .toBeVisible();
  });

  it("keeps the chosen candidate after a confirmation that names the count", async () => {
    let merged: unknown = null;
    serve([group], { pending_groups: 1, recoverable_bytes: 3_145_728 });
    worker.use(
      http.post("*/api/v1/duplicates/groups/:id/merge", async ({ request }) => {
        merged = await request.json();
        return HttpResponse.json({ group_id: "g1", recovered_bytes: 1_048_576 });
      }),
    );
    const screen = await renderDuplicates();

    await screen
      .getByRole("button", { name: t("duplicates.keepThis") })
      .first()
      .click();
    await expect
      .element(screen.getByRole("alertdialog", { name: t("duplicates.keep.title", { count: 1 }) }))
      .toBeVisible();
    await screen.getByRole("button", { name: t("duplicates.keep.confirm", { count: 1 }) }).click();

    await expect.poll(() => merged).toEqual({ keeper_asset_id: "a1" });
  });

  it("dismisses a set without a confirmation", async () => {
    let dismissed = false;
    serve([group], { pending_groups: 1 });
    worker.use(
      http.post("*/api/v1/duplicates/groups/:id/dismiss", () => {
        dismissed = true;
        return HttpResponse.json({});
      }),
    );
    const screen = await renderDuplicates();
    await screen.getByRole("button", { name: t("duplicates.dismiss.action") }).click();
    await expect.poll(() => dismissed).toBe(true);
  });

  it("shows the failure with a retry when the sets cannot load", async () => {
    worker.use(
      http.get("*/api/v1/duplicates/summary", () => HttpResponse.json({ pending_groups: 1 })),
      http.get("*/api/v1/duplicates/groups", () =>
        HttpResponse.json({ title: "Failed" }, { status: 500 }),
      ),
    );
    const screen = await renderDuplicates();
    await expect.element(screen.getByText(t("collectionState.error.title"))).toBeVisible();
  });
});
