import { page } from "vite-plus/test/browser";
import { beforeEach, describe, expect, it } from "vite-plus/test";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import { TimeJumpControl } from "./TimeJumpControl";
import type { TimelineBucket } from "../../../api/useTimelineHistogram";

const HISTOGRAM = {
  status: "ready" as const,
  totalVisible: 50,
  buckets: [
    { month: "2026-11", count: 40, offset: 0 },
    { month: "2025-07", count: 10, offset: 40 },
  ],
};

describe("TimeJumpControl", () => {
  beforeEach(async () => {
    await page.viewport(1100, 800);
  });

  it("jumps to the chosen month's list offset and returns to the latest month", async () => {
    const jumped: TimelineBucket[] = [];
    let latest = 0;
    const screen = await renderWithProviders(
      <TimeJumpControl
        histogram={HISTOGRAM}
        activeMonth="2026-11"
        onJumpToMonth={(bucket) => jumped.push(bucket)}
        onJumpToLatest={() => {
          latest += 1;
        }}
      />,
      { router: false },
    );

    await screen.getByTestId("time-jump-trigger").click();
    const july = document.querySelector<HTMLElement>('[data-month="2025-07"]');
    if (!july) throw new Error("July 2025 is not in the matrix");
    july.click();
    expect(jumped).toEqual([{ month: "2025-07", count: 10, offset: 40 }]);
    expect(latest).toBe(0);
  });

  it("returns to the latest month from an older month", async () => {
    let latest = 0;
    const screen = await renderWithProviders(
      <TimeJumpControl
        histogram={HISTOGRAM}
        activeMonth="2025-07"
        jumpedToLatest={false}
        onJumpToMonth={() => undefined}
        onJumpToLatest={() => {
          latest += 1;
        }}
      />,
      { router: false },
    );

    await screen.getByTestId("time-jump-trigger").click();
    await screen.getByRole("button", { name: t("assets.timeJump.latest"), exact: true }).click();
    expect(latest).toBe(1);
  });

  it("keeps the active month ring inside the matrix padding", async () => {
    const screen = await renderWithProviders(
      <TimeJumpControl
        histogram={HISTOGRAM}
        activeMonth="2026-11"
        onJumpToMonth={() => undefined}
        onJumpToLatest={() => undefined}
      />,
      { router: false },
    );

    await screen.getByTestId("time-jump-trigger").click();
    const cell = document.querySelector<HTMLElement>('[data-month="2026-11"]');
    if (!cell) throw new Error("November 2026 is not in the matrix");
    const matrix = screen.getByTestId("time-jump-matrix").element() as HTMLElement;
    const cellBox = cell.getBoundingClientRect();
    const matrixBox = matrix.getBoundingClientRect();
    expect(cellBox.top).toBeGreaterThanOrEqual(matrixBox.top);
    expect(cellBox.right).toBeLessThanOrEqual(matrixBox.right + 1);
    expect(cell.className).toContain("ring-2");
  });
});
