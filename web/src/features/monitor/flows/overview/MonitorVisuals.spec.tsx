import { afterEach, expect, test } from "vite-plus/test";
import { cdp, page } from "vite-plus/test/browser";
import { renderWithProviders } from "@test/render";
import { http, HttpResponse, worker } from "@test/msw";
import { t } from "@test/i18n";
import type { components } from "@/lib/http-commons/schema";
import { MLMonitor } from "./MLMonitor";
import { CapabilitiesMonitor } from "./CapabilitiesMonitor";
import "@/styles/App.css";

const runtime = {
  discovery_state: "degraded",
  counts: { discovered: 6, active: 4, incompatible: 1, unavailable: 1 },
  nodes: Array.from({ length: 6 }, (_, index) => ({
    id: `fixture-hub-${index}`,
    endpoint: `192.0.2.${index + 1}:5866`,
    transport: index === 1 ? "unavailable" : "ready",
    compatibility: index === 2 ? "incompatible" : "compatible",
    error_code: index === 2 ? "protocol_incompatible" : undefined,
    tasks: [
      {
        model: index === 5 ? "ppocr" : "siglip2",
        task: index === 5 ? "ocr" : "semantic_image_embed",
      },
    ],
  })),
  backends: [
    {
      source: "mdns",
      state: "healthy",
      last_scan_succeeded_at: "2026-09-18T04:00:23Z",
      next_scan_at: "2026-09-18T04:00:53Z",
      matched_count: 6,
      rejected_count: 0,
      consecutive_failures: 0,
      last_outcome: "success",
    },
  ],
} satisfies components["schemas"]["dto.LumenRuntimeDTO"];
const capability = {
  ml: {
    discovery_state: "degraded",
    tasks: {
      semantic_image_embed: { enabled: true, available: true },
      semantic_text_embed: { enabled: true, available: false },
      face_recognition: { enabled: false, available: false },
      ocr: { enabled: true, available: true },
      bioclip_classify: { enabled: true, available: false },
    },
  },
  llm: {
    agent_enabled: false,
    configured: true,
    provider: "fixture-provider",
    model_name: "fixture-model",
  },
} satisfies components["schemas"]["dto.CapabilitiesResponseDTO"];
function serve() {
  worker.use(
    http.get("*/api/v1/assets/indexing/stats", () =>
      HttpResponse.json({
        photo_total: 2000,
        video_total: 240,
        reindex_jobs: 3,
        tasks: {
          semantic: { total_count: 2000, indexed_count: 1640, queued_jobs: 32 },
          video_semantic: { total_count: 240, indexed_count: 144, queued_jobs: 8 },
          ocr: { total_count: 2000, indexed_count: 1880, queued_jobs: 12 },
          face: { total_count: 2000, indexed_count: 1520, queued_jobs: 32 },
          bioclip: { total_count: 200, indexed_count: 90 },
        },
      }),
    ),
    http.get("*/api/v1/capabilities", () => HttpResponse.json(capability)),
    http.get("*/api/v1/admin/lumen/runtime", () => HttpResponse.json(runtime)),
  );
}
afterEach(async () => {
  await cdp().send("Emulation.clearDeviceMetricsOverride");
  await page.viewport(1280, 900);
});

for (const theme of ["light", "dark"])
  for (const width of [390, 800, 1280]) {
    test(`three primary visuals stay readable at ${width}px in ${theme}`, async () => {
      await cdp().send("Emulation.setDeviceMetricsOverride", {
        width: 1600,
        height: 2400,
        deviceScaleFactor: 1,
        mobile: false,
      });
      await page.viewport(width, 1000);
      serve();
      const wrap = (view: React.ReactNode) => (
        <main
          data-theme={theme}
          className="min-h-screen bg-base-100 p-6 text-base-content"
          style={{ fontFamily: "system-ui, sans-serif" }}
        >
          {view}
        </main>
      );
      let screen = await renderWithProviders(wrap(<MLMonitor />));
      await expect.element(screen.getByText("82%", { exact: true })).toBeVisible();
      const fields = [...screen.container.querySelectorAll(".monitor-weave > section")];
      const tops = fields.map((field) => Math.round(field.getBoundingClientRect().top));
      expect(tops.filter((top) => top === tops[0])).toHaveLength(
        width === 1280 ? 5 : width === 800 ? 3 : 2,
      );
      const capture = async (name: string) => {
        expect(screen.container.scrollWidth).toBeLessThanOrEqual(width);
        if (import.meta.env.VITE_MONITOR_SCREENSHOTS) {
          await page.viewport(width, Math.max(1000, document.body.scrollHeight));
          await page.screenshot({
            path: `../../../../../.local/monitor-qa/${name}-${theme}-${width}.png`,
          });
          await page.viewport(width, 1000);
        }
      };
      await capture("ml");
      await screen.unmount();
      await screen.unmount();
      screen = await renderWithProviders(wrap(<CapabilitiesMonitor />));
      const orbit = screen.getByRole("group", { name: t("monitor.capabilities.orbitLabel") });
      await expect
        .element(orbit.getByRole("button", { name: "fixture-hub-0", exact: false }))
        .toBeVisible();
      for (const node of screen.container.querySelectorAll(".monitor-node")) {
        const bounds = node.getBoundingClientRect();
        expect(bounds.left).toBeGreaterThanOrEqual(0);
        expect(bounds.right).toBeLessThanOrEqual(width);
      }
      await capture("capabilities");
    });
  }

test("the center selects discovery and reopens the inspector after viewing a node", async () => {
  serve();
  const screen = await renderWithProviders(<CapabilitiesMonitor />);
  const orbit = screen.getByRole("group", { name: t("monitor.capabilities.orbitLabel") });
  await expect.element(screen.getByText("mdns", { exact: true })).toBeVisible();
  await expect.element(screen.getByRole("table")).not.toBeInTheDocument();
  await expect
    .element(screen.getByRole("button", { name: t("settings.aiSettings.taskNames.ocr") }))
    .not.toBeInTheDocument();
  await screen.getByRole("button", { name: t("common.next"), exact: true }).click();
  await orbit.hover();
  await orbit.getByRole("button", { name: "fixture-hub-5", exact: false }).click();
  await expect
    .element(orbit.getByRole("button", { name: "fixture-hub-5", exact: false }))
    .toHaveAttribute("aria-pressed", "true");
  await screen.getByText(t("monitor.capabilities.nodeDetails"), { exact: true }).click();
  const details = screen.getByRole("region", { name: t("monitor.snapshot.selection") });
  await expect.element(details).toMatchTextContent("ocr / ocr");
  await expect.element(details.getByText("192.0.2.6:5866", { exact: true })).toBeVisible();
  await screen
    .getByRole("complementary")
    .getByRole("button", { name: "fixture-hub-5", exact: false })
    .click();
  await expect.element(details).not.toBeInTheDocument();
  const center = orbit.getByRole("button", { name: t("app.name"), exact: true });
  await center.click();
  await expect.element(center).toHaveAttribute("aria-pressed", "true");
  await expect
    .element(screen.getByText("fixture-provider", { exact: false }))
    .not.toBeInTheDocument();
  await expect.element(details).not.toBeInTheDocument();
  await expect.element(screen.getByText("mdns", { exact: true })).toBeVisible();
});
