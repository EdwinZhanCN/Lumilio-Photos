import "./test-styles";
import { describe, expect, it } from "vitest";
import { render } from "vitest-browser-react";
import { Button, Popover } from "@lumilio/ui";

describe("Popover", () => {
  it("stays inside the viewport near the right and bottom edges", async () => {
    const screen = await render(
      <div className="fixed right-1 bottom-1">
        <Popover trigger={<Button>Filter</Button>} title="Filter" side="bottom" align="end">
          <div className="h-96 w-72">Content</div>
        </Popover>
      </div>,
    );
    await screen.getByRole("button", { name: "Filter" }).click();
    const popup = screen.getByRole("dialog");
    await expect.element(popup).toBeVisible();
    await new Promise((resolve) => setTimeout(resolve, 300));

    const rect = popup.element().getBoundingClientRect();
    expect(rect.left).toBeGreaterThanOrEqual(0);
    expect(rect.top).toBeGreaterThanOrEqual(0);
    expect(rect.right).toBeLessThanOrEqual(window.innerWidth);
    expect(rect.bottom).toBeLessThanOrEqual(window.innerHeight);
  });
});
