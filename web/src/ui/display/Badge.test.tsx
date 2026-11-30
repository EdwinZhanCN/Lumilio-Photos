import { describe, expect, it } from "vitest";
import { render } from "vitest-browser-react";
import { Badge } from "@lumilio/ui";

describe("Badge", () => {
  it("renders its text and defaults to the neutral tone", async () => {
    const screen = await render(<Badge>RAW</Badge>);
    const badge = screen.getByText("RAW");
    await expect.element(badge).toBeVisible();
    await expect.element(badge).toHaveAttribute("data-tone", "neutral");
  });

  it("reports a coloured tone and the plain variant", async () => {
    const screen = await render(
      <Badge tone="warning" variant="plain">
        Missing
      </Badge>,
    );
    const badge = screen.getByText("Missing");
    await expect.element(badge).toHaveAttribute("data-tone", "warning");
    await expect.element(badge).toHaveAttribute("data-variant", "plain");
  });
});
