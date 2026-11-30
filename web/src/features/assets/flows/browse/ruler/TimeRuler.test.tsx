import { useRef } from "react";
import { page } from "vite-plus/test/browser";
import { beforeEach, describe, expect, it } from "vite-plus/test";
import { renderWithProviders } from "@test/render";
import type { BrowseGroup } from "../../../types";
import type { TimelineHistogram } from "../../../api/useTimelineHistogram";
import { TimeRuler } from "./TimeRuler";

const group = (month: string): BrowseGroup => ({
  key: `date:month:${month}`,
  items: [
    {
      type: "media_item",
      id: `media:${month}`,
      mediaItemId: month,
      asset: { asset_id: month, taken_time: `${month}-10T12:00:00Z`, capture_offset_minutes: 0 },
    },
  ],
});

const GROUPS = [group("2025-03"), group("2024-12"), group("2023-06")];

function Harness({ histogram }: { histogram: TimelineHistogram }) {
  const scrollRef = useRef<HTMLDivElement>(null);
  return (
    <div style={{ position: "relative", width: 400, height: 300 }}>
      <div ref={scrollRef} data-testid="scroller" style={{ height: 300, overflowY: "auto" }}>
        {GROUPS.map((entry) => (
          <section key={entry.key} data-group-key={entry.key} style={{ height: 600 }} />
        ))}
      </div>
      <TimeRuler
        scrollRef={scrollRef}
        groups={GROUPS}
        sortBy="date_captured"
        histogram={histogram}
        contentKey={GROUPS.length}
      />
    </div>
  );
}

const hover = (rail: HTMLElement, fraction: number, type = "pointermove", buttons = 0) => {
  const rect = rail.getBoundingClientRect();
  rail.dispatchEvent(
    new PointerEvent(type, {
      bubbles: true,
      clientX: rect.left + 4,
      clientY: rect.top + rect.height * fraction,
      buttons,
      pointerId: 1,
    }),
  );
};

describe("TimeRuler", () => {
  // The ruler is drawn from the small breakpoint up.
  beforeEach(async () => {
    await page.viewport(1000, 800);
  });

  it("labels the years of the loaded wall while month counts are unavailable", async () => {
    const screen = await renderWithProviders(<Harness histogram={{ status: "unavailable" }} />, {
      router: false,
    });

    await expect.element(screen.getByText("2025")).toBeVisible();
    await expect.element(screen.getByText("2024")).toBeVisible();
    await expect.element(screen.getByText("2023")).toBeVisible();
    // No invented counts: without them every hairline would be equal.
    expect(document.querySelectorAll("[data-testid='time-ruler'] > i")).toHaveLength(0);
  });

  it("rides the date beside the pointer while hovered, and the wall follows a drag", async () => {
    const screen = await renderWithProviders(<Harness histogram={{ status: "unavailable" }} />, {
      router: false,
    });
    const rail = screen.getByTestId("time-ruler").element() as HTMLElement;
    const scroller = screen.getByTestId("scroller").element() as HTMLElement;

    hover(rail, 0.5);
    await expect
      .element(screen.getByText(new RegExp("December 2024")))
      .toBeVisible();
    expect(scroller.scrollTop).toBe(0);

    hover(rail, 0.9, "pointerdown", 1);
    await expect.poll(() => scroller.scrollTop).toBeGreaterThan(900);
  });

  it("draws a hairline per month, as long as that month is busy, with its count in the bubble", async () => {
    const screen = await renderWithProviders(
      <Harness
        histogram={{
          status: "ready",
          buckets: [
            { month: "2025-03", count: 400 },
            { month: "2024-12", count: 100 },
            { month: "2023-06", count: 200 },
          ],
        }}
      />,
      { router: false },
    );

    const lines = Array.from(
      document.querySelectorAll<HTMLElement>("[data-testid='time-ruler'] > i"),
    );
    expect(lines).toHaveLength(3);
    expect(lines.map((line) => line.style.width)).toEqual(["20px", "5px", "10px"]);

    const rail = screen.getByTestId("time-ruler").element() as HTMLElement;
    hover(rail, 0);
    await expect.element(screen.getByText(/March 2025/)).toBeVisible();
    await expect.element(screen.getByText(/400/)).toBeVisible();
  });
});
