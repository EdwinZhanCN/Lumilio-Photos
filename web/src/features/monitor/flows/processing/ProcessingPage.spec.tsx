import { describe, expect, it } from "vite-plus/test";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { seedSession } from "@test/session";
import { t } from "@test/i18n";
import type { components } from "@/lib/http-commons/schema";
import ProcessingPage from "./ProcessingPage";
import { useProcessingSummary } from "../../index";

type Summary = components["schemas"]["Summary"];
type Stage = components["schemas"]["StageSummary"];

function stage(
  id: Stage["id"],
  group: "media" | "catalog",
  counts: Partial<Pick<Stage, "queued" | "running" | "retrying" | "failed">> = {},
): Stage {
  const failed = counts.failed ?? 0;
  const retrying = counts.retrying ?? 0;
  const running = counts.running ?? 0;
  const queued = counts.queued ?? 0;
  return {
    id,
    group,
    unit: group === "media" ? "files" : "updates",
    queued,
    running,
    retrying,
    failed,
    remaining: queued + running + retrying,
    retryable: true,
    status:
      failed > 0
        ? "attention"
        : retrying > 0
          ? "retrying"
          : running > 0
            ? "working"
            : queued > 0
              ? "waiting"
              : "idle",
    last_activity_at: "2026-09-22T20:25:40Z",
  };
}

const healthy = {
  generated_at: "2026-09-22T20:26:00Z",
  overview: {
    media_total: 0,
    media_in_progress: 0,
    running: 0,
    failed_media: 0,
    catalog_pending: 0,
  },
  stages: [stage("metadata", "media"), stage("events", "catalog")],
} satisfies Summary;

const busy = {
  ...healthy,
  overview: {
    media_total: 12,
    media_in_progress: 12,
    running: 2,
    failed_media: 0,
    catalog_pending: 0,
  },
  stages: [stage("metadata", "media", { queued: 10, running: 2 }), stage("events", "catalog")],
} satisfies Summary;

const failing = {
  ...healthy,
  overview: {
    media_total: 12,
    media_in_progress: 12,
    running: 0,
    failed_media: 1,
    catalog_pending: 0,
  },
  stages: [
    stage("metadata", "media", { queued: 12, failed: 1 }),
    stage("thumbnails", "media", { retrying: 2 }),
    stage("events", "catalog"),
  ],
} satisfies Summary;

function serve(summary: Summary) {
  worker.use(
    http.get("*/api/v1/admin/processing", () => HttpResponse.json(summary)),
    http.get("*/api/v1/admin/processing/stages/:stage/items", () =>
      HttpResponse.json({
        items: [
          {
            subject_id: "asset-1",
            asset_id: "asset-1",
            label: "IMG_4471.HEIC",
            reason_code: "unsupported_media",
            attempts: 3,
            updated_at: "2026-09-22T20:10:00Z",
          },
        ],
      }),
    ),
  );
}

describe("ProcessingPage status sentence", () => {
  it("says everything is processed when nothing is left", async () => {
    serve(healthy);
    const screen = await renderWithProviders(<ProcessingPage />);
    await expect
      .element(
        screen.getByRole("status").getByText(t("monitor.processing.sentence.ok"), { exact: true }),
      )
      .toBeVisible();
    await expect
      .element(screen.getByRole("heading", { name: t("ledger.attention.label") }))
      .not.toBeInTheDocument();
  });

  it("says work is in progress while deliveries run", async () => {
    serve(busy);
    const screen = await renderWithProviders(<ProcessingPage />);
    const what = t("monitor.processing.count.files", { count: 12 });
    await expect
      .element(
        screen
          .getByRole("status")
          .getByText(t("monitor.processing.sentence.inProgress", { count: 12, what }) + ".", {
            exact: true,
          }),
      )
      .toBeVisible();
  });

  it("says what failed and what waits, and lists the failure with its reason", async () => {
    serve(failing);
    const screen = await renderWithProviders(<ProcessingPage />);
    const attention = t("monitor.processing.sentence.attention", {
      count: 1,
      what: t("monitor.processing.count.files", { count: 1 }),
    });
    const waiting = t("monitor.processing.sentence.waiting", {
      count: 12,
      what: t("monitor.processing.count.files", { count: 12 }),
    });
    await expect
      .element(
        screen.getByRole("status").getByText(`${attention} and ${waiting}.`, { exact: true }),
      )
      .toBeVisible();
    await expect
      .element(screen.getByRole("heading", { name: t("ledger.attention.label") }))
      .toBeVisible();
    await expect.element(screen.getByText("IMG_4471.HEIC")).toBeVisible();
    await expect
      .element(screen.getByText(t("monitor.processing.reasons.unsupported"), { exact: true }))
      .toBeVisible();
    // The retrying stage is the only other stage that carries a badge.
    await expect
      .element(
        screen.getByText(
          t("monitor.processing.state.retrying", {
            what: t("monitor.processing.units.file", { count: 2 }),
          }),
        ),
      )
      .toBeVisible();
  });

  it("retries one file through the per-file path and opens its details", async () => {
    serve(failing);
    let body: unknown;
    worker.use(
      http.post("*/api/v1/assets/asset-1/reprocess", async ({ request }) => {
        body = await request.json();
        return HttpResponse.json({});
      }),
    );
    const screen = await renderWithProviders(<ProcessingPage />);
    await screen.getByRole("button", { name: t("common.retry"), exact: true }).click();
    await expect.poll(() => body).toEqual({ tasks: ["analyze"] });

    await screen.getByRole("button", { name: t("monitor.processing.detailsAction") }).click();
    const dialog = screen.getByRole("dialog");
    await expect.element(dialog.getByText("asset-1", { exact: true })).toBeVisible();
    await expect
      .element(dialog.getByText(t("monitor.processing.reasons.unsupported")))
      .toBeVisible();
  });

  it("retries a whole failing stage", async () => {
    serve(failing);
    let stagePath = "";
    worker.use(
      http.post("*/api/v1/admin/processing/stages/:stage/retry", ({ params }) => {
        stagePath = String(params.stage);
        return HttpResponse.json({ accepted: 1, remaining: 0 });
      }),
    );
    const screen = await renderWithProviders(<ProcessingPage />);
    await screen.getByRole("button", { name: t("monitor.processing.retryAll") }).click();
    await expect.poll(() => stagePath).toBe("metadata");
  });

  it("keeps the stage row when its failed files cannot be listed", async () => {
    serve(failing);
    worker.use(
      http.get("*/api/v1/admin/processing/stages/:stage/items", () =>
        HttpResponse.json({}, { status: 500 }),
      ),
    );
    const screen = await renderWithProviders(<ProcessingPage />);
    await expect.element(screen.getByText(t("monitor.processing.itemsFailed"))).toBeVisible();
    await expect
      .element(screen.getByRole("button", { name: t("monitor.processing.retryAll") }))
      .toBeVisible();
  });

  it("says it could not read processing when the snapshot fails", async () => {
    worker.use(http.get("*/api/v1/admin/processing", () => HttpResponse.json({}, { status: 500 })));
    const screen = await renderWithProviders(<ProcessingPage />);
    await expect
      .element(
        screen.getByRole("status").getByText(t("monitor.processing.unreadable"), { exact: true }),
      )
      .toBeVisible();
    await expect
      .element(screen.getByRole("button", { name: t("common.retry"), exact: true }))
      .toBeVisible();
  });

  it("opens Diagnostics as a dialog", async () => {
    serve(healthy);
    worker.use(
      http.get("*/api/v1/admin/processing/diagnostics", () =>
        HttpResponse.json({ completed: 7, queues: [] }),
      ),
    );
    const screen = await renderWithProviders(<ProcessingPage />);
    await screen.getByRole("button", { name: t("monitor.processing.diagnostics.title") }).click();
    await expect
      .element(screen.getByRole("dialog").getByText(t("monitor.delivery.completed")))
      .toBeVisible();
  });
});

function Probe() {
  const line = useProcessingSummary();
  return <p>{`${line.state}:${line.waiting}:${line.failed}`}</p>;
}

describe("useProcessingSummary", () => {
  it("reports attention with the waiting and failed counts for an administrator", async () => {
    seedSession({ user_id: 1, username: "admin", role: "admin" });
    serve(failing);
    const screen = await renderWithProviders(<Probe />, { auth: true });
    await expect.element(screen.getByText("attention:12:1")).toBeVisible();
  });

  it("is unknown for a user who cannot read processing, without asking", async () => {
    seedSession({ user_id: 2, username: "alex", role: "user" });
    let asked = false;
    worker.use(
      http.get("*/api/v1/admin/processing", () => {
        asked = true;
        return HttpResponse.json({}, { status: 403 });
      }),
    );
    const screen = await renderWithProviders(<Probe />, { auth: true });
    await expect.element(screen.getByText("unknown:0:0")).toBeVisible();
    expect(asked).toBe(false);
  });

  it("is unknown when the read is refused", async () => {
    seedSession({ user_id: 1, username: "admin", role: "admin" });
    worker.use(http.get("*/api/v1/admin/processing", () => HttpResponse.json({}, { status: 403 })));
    const screen = await renderWithProviders(<Probe />, { auth: true });
    await expect.element(screen.getByText("unknown:0:0")).toBeVisible();
  });
});
