import "@/styles/App.css";
import { describe, expect, it } from "vite-plus/test";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import type { components } from "@/lib/http-commons/schema";
import { LumenIntelligencePage } from "./LumenIntelligencePage";

type Stats = components["schemas"]["AssetIndexingStatsResponseDTO"];
type Runtime = components["schemas"]["LumenRuntimeDTO"];

const task = (indexed: number, total: number) => ({
  indexed_count: indexed,
  queued_jobs: 0,
  total_count: total,
});

function stats(indexed: number, total: number): Stats {
  return {
    photo_total: total,
    video_total: 0,
    reindex_jobs: 0,
    tasks: {
      semantic: task(indexed, total),
      video_semantic: task(0, 0),
      face: task(0, total),
      ocr: task(0, total),
      bioclip: task(0, 0),
    },
  };
}

const runtime = (nodes: Omit<Runtime["nodes"][number], "endpoint" | "sources">[]): Runtime => ({
  captured_at: "2026-11-30T12:00:00Z",
  discovery_state: "healthy",
  backends: [],
  counts: {
    discovered: nodes.length,
    active: nodes.length,
    connecting: 0,
    unavailable: 0,
    pending: 0,
    incompatible: 0,
  },
  nodes: nodes.map((node) => ({ endpoint: `${node.id}:5866`, sources: ["mdns"], ...node })),
});

function serve(indexing: Stats, lumen: Runtime) {
  worker.use(
    http.get("*/api/v1/assets/indexing/stats", () => HttpResponse.json(indexing)),
    http.get("*/api/v1/admin/lumen/runtime", () => HttpResponse.json(lumen)),
  );
}

describe("Lumen Intelligence page", () => {
  it("reads the real coverage and nodes while the map layers are unavailable", async () => {
    serve(
      stats(104, 133),
      runtime([
        {
          id: "studio-mac.local",
          transport: "ready",
          compatibility: "compatible",
          tasks: [{ task: "semantic_image_embed", model: "siglip2" }],
        },
      ]),
    );
    const screen = await renderWithProviders(<LumenIntelligencePage />);
    await expect
      .element(screen.getByText(t("monitor.lumen.status.reading", { count: 133, understood: 104 })))
      .toBeVisible();
    await expect.element(screen.getByText("studio-mac.local")).toBeVisible();
    await expect
      .element(
        screen.getByText(t("monitor.lumen.coverage.numbers", { understood: 104, total: 133 })),
      )
      .toBeVisible();
  });

  it("says no node is connected, from the runtime", async () => {
    serve(stats(0, 133), runtime([]));
    const screen = await renderWithProviders(<LumenIntelligencePage />);
    await expect.element(screen.getByText(t("monitor.lumen.status.noNode"))).toBeVisible();
  });

  it("says everything is understood when coverage is complete", async () => {
    serve(stats(133, 133), runtime([]));
    const screen = await renderWithProviders(<LumenIntelligencePage />);
    await expect
      .element(screen.getByText(t("monitor.lumen.status.allUnderstood", { count: 133 })))
      .toBeVisible();
  });

  it("does not claim progress it cannot read", async () => {
    worker.use(
      http.get("*/api/v1/assets/indexing/stats", () => new HttpResponse(null, { status: 500 })),
      http.get("*/api/v1/admin/lumen/runtime", () => HttpResponse.json(runtime([]))),
    );
    const screen = await renderWithProviders(<LumenIntelligencePage />);
    await expect.element(screen.getByText(t("monitor.lumen.status.error"))).toBeVisible();
  });

  it("starts a reindex for one capability after confirming", async () => {
    let body: unknown;
    serve(
      stats(104, 133),
      runtime([
        {
          id: "studio-mac.local",
          transport: "ready",
          compatibility: "compatible",
          tasks: [{ task: "semantic_image_embed", model: "siglip2" }],
        },
      ]),
    );
    worker.use(
      http.post("*/api/v1/assets/indexing/rebuild", async ({ request }) => {
        body = await request.json();
        return HttpResponse.json({ disabled_tasks: [] });
      }),
    );
    const screen = await renderWithProviders(<LumenIntelligencePage />);
    await screen
      .getByRole("button", {
        name: t("monitor.lumen.coverage.reindexNamed", {
          capability: t("settings.aiSettings.taskNames.semantic"),
        }),
      })
      .click();
    await expect
      .element(screen.getByText(t("monitor.lumen.reindex.missing", { count: 29 })))
      .toBeVisible();
    await screen.getByRole("button", { name: t("monitor.lumen.reindex.confirm") }).click();
    await expect.poll(() => body).toMatchObject({ tasks: ["semantic"], missing_only: true });
  });
});
