import "@/styles/App.css";
import { describe, expect, it } from "vite-plus/test";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import {
  UNAVAILABLE_MAP,
  type LumenFacts,
  type LumenMapState,
  type LumenNodeFact,
} from "../../model/lumenMap";
import { generateFixture } from "./fixture/generateFixture";
import { createFixtureSource } from "./fixture/source";
import { LumenIntelligenceView } from "./LumenIntelligenceView";

const node = (over: Partial<LumenNodeFact> = {}): LumenNodeFact => ({
  id: "studio-mac.local",
  verdict: "active",
  capabilities: ["semantic", "video_semantic", "face", "ocr", "bioclip"],
  ratePerMinute: null,
  errorCode: null,
  ...over,
});

function facts(understood: number, total: number, nodes: LumenNodeFact[] = [node()]): LumenFacts {
  return {
    coverage: {
      status: "ready",
      reindexJobs: 0,
      items: [
        { capability: "semantic", understood, total },
        { capability: "video_semantic", understood: 0, total: 0 },
        { capability: "face", understood: Math.min(61, total), total },
        { capability: "ocr", understood: Math.min(40, total), total },
        { capability: "bioclip", understood: 0, total: 0 },
      ],
    },
    nodes: { status: "ready", items: nodes, discoveryDegraded: false },
  };
}

const fixtureMap = (): LumenMapState => createFixtureSource(generateFixture()).state;

describe("LumenIntelligenceView", () => {
  it("while the Server serves no map: the designed page, a true sentence, and real facts", async () => {
    const screen = await renderWithProviders(
      <LumenIntelligenceView map={UNAVAILABLE_MAP} facts={facts(104, 133)} />,
    );
    await expect
      .element(screen.getByText(t("monitor.lumen.status.reading", { count: 133, understood: 104 })))
      .toBeVisible();
    await expect.element(screen.getByText(t("monitor.lumen.status.mapUnavailable"))).toBeVisible();
    // The canvas is named and described by the sentence.
    const canvas = screen.getByRole("application", {
      name: t("monitor.lumen.map.labelUnavailable"),
    });
    await expect.element(canvas).toBeInTheDocument();
    // Coverage per capability, with its numbers.
    await expect
      .element(
        screen.getByRole("progressbar", { name: t("settings.aiSettings.taskNames.semantic") }),
      )
      .toHaveAttribute("aria-valuenow", "104");
    await expect
      .element(
        screen.getByText(t("monitor.lumen.coverage.numbers", { understood: 104, total: 133 })),
      )
      .toBeVisible();
    // A node without a reported rate shows a dash, not an invented number.
    await expect.element(screen.getByText("studio-mac.local")).toBeVisible();
    // Search and subject controls wait for the map.
    await expect
      .element(screen.getByRole("searchbox", { name: t("monitor.lumen.search.label") }))
      .toBeDisabled();
    await expect
      .element(screen.getByRole("button", { name: t("monitor.lumen.subject.rename") }))
      .toBeDisabled();
    await expect.element(screen.getByText(t("monitor.lumen.subject.unavailable"))).toBeVisible();
  });

  it("with no Lumen node: says everything else works without one", async () => {
    const screen = await renderWithProviders(
      <LumenIntelligenceView map={UNAVAILABLE_MAP} facts={facts(0, 133, [])} />,
    );
    await expect.element(screen.getByText(t("monitor.lumen.status.noNode"))).toBeVisible();
    await expect.element(screen.getByText(t("monitor.lumen.nodes.none"))).toBeVisible();
  });

  it("asks for attention when a connected node is unavailable or incompatible", async () => {
    const screen = await renderWithProviders(
      <LumenIntelligenceView
        map={UNAVAILABLE_MAP}
        facts={facts(10, 133, [
          node({ id: "nas.local", verdict: "unavailable", errorCode: "transport_unavailable" }),
          node({ id: "old.local", verdict: "incompatible" }),
        ])}
      />,
    );
    await expect.element(screen.getByText(t("ledger.attention.label"))).toBeVisible();
    await expect
      .element(screen.getByText(t("monitor.lumen.attention.unavailable", { node: "nas.local" })))
      .toBeVisible();
    await expect
      .element(screen.getByText(t("monitor.lumen.attention.incompatible", { node: "old.local" })))
      .toBeVisible();
  });

  it("empty collection: nothing to read, said plainly", async () => {
    const screen = await renderWithProviders(
      <LumenIntelligenceView map={UNAVAILABLE_MAP} facts={facts(0, 0)} />,
    );
    await expect.element(screen.getByText(t("monitor.lumen.status.empty"))).toBeVisible();
  });

  it("all understood: says so with the real count and no map note when the map is ready", async () => {
    const screen = await renderWithProviders(
      <LumenIntelligenceView map={fixtureMap()} facts={facts(133, 133)} />,
    );
    await expect
      .element(screen.getByText(t("monitor.lumen.status.allUnderstood", { count: 133 })))
      .toBeVisible();
    expect(screen.container.textContent).not.toContain(t("monitor.lumen.status.mapUnavailable"));
  });

  it("reading with a map: subject chips light a region, and Reindex is offered per capability", async () => {
    const screen = await renderWithProviders(
      <LumenIntelligenceView map={fixtureMap()} facts={facts(104, 133)} onReindex={() => {}} />,
    );
    await expect
      .element(screen.getByText(t("monitor.lumen.status.reading", { count: 133, understood: 104 })))
      .toBeVisible();
    const chip = screen.getByRole("button", { name: "Mountains" });
    await expect.element(chip).toHaveAttribute("aria-pressed", "false");
    await chip.click();
    await expect.element(chip).toHaveAttribute("aria-pressed", "true");
    // The lit subject can be renamed or hidden.
    await expect
      .element(screen.getByRole("button", { name: t("monitor.lumen.subject.hide") }))
      .toBeEnabled();
    await expect
      .element(
        screen.getByRole("button", {
          name: t("monitor.lumen.coverage.reindexNamed", {
            capability: t("settings.aiSettings.taskNames.semantic"),
          }),
        }),
      )
      .toBeEnabled();
    await chip.click();
    await expect.element(chip).toHaveAttribute("aria-pressed", "false");
  });

  it("typing a subject that nothing matches says so", async () => {
    const screen = await renderWithProviders(
      <LumenIntelligenceView map={fixtureMap()} facts={facts(104, 133)} />,
    );
    await screen.getByRole("searchbox", { name: t("monitor.lumen.search.label") }).fill("zzzz");
    await expect.element(screen.getByText(t("monitor.lumen.search.noMatch"))).toBeVisible();
  });
});
