import { describe, expect, it } from "vitest";
import { render } from "vitest-browser-react";
import { Count } from "@lumilio/ui";

describe("Count", () => {
  it("shows the new value after a rerender", async () => {
    const screen = await render(<Count value={3} />);
    await expect.element(screen.getByText("3")).toBeVisible();
    await screen.rerender(<Count value={4} />);
    await expect.element(screen.getByText("4")).toBeVisible();
    expect(screen.container.textContent).toBe("4");
  });

  it("uses a custom format and stays quiet for screen readers", async () => {
    const screen = await render(<Count value={1200} format={(n) => `${n / 1000}k`} />);
    await expect.element(screen.getByText("1.2k")).toBeVisible();
    expect(screen.container.firstElementChild?.getAttribute("aria-live")).toBe("off");
  });
});
