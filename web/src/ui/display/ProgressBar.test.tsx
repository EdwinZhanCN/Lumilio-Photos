import { describe, expect, it } from "vitest";
import { render } from "vitest-browser-react";
import { ProgressBar } from "@lumilio/ui";

describe("ProgressBar", () => {
  it("exposes its value, range and name", async () => {
    const screen = await render(<ProgressBar value={31} aria-label="Indexed" />);
    const bar = screen.getByRole("progressbar", { name: "Indexed" });
    await expect.element(bar).toHaveAttribute("aria-valuenow", "31");
    await expect.element(bar).toHaveAttribute("aria-valuemin", "0");
    await expect.element(bar).toHaveAttribute("aria-valuemax", "100");
  });

  it("clamps the value into the range", async () => {
    const screen = await render(<ProgressBar value={250} max={200} aria-label="Over" />);
    const bar = screen.getByRole("progressbar");
    await expect.element(bar).toHaveAttribute("aria-valuenow", "200");
    await screen.rerender(<ProgressBar value={-5} aria-label="Under" />);
    await expect.element(screen.getByRole("progressbar")).toHaveAttribute("aria-valuenow", "0");
  });

  it("has no value while indeterminate", async () => {
    const screen = await render(<ProgressBar indeterminate aria-label="Working" />);
    await expect.element(screen.getByRole("progressbar")).not.toHaveAttribute("aria-valuenow");
  });
});
