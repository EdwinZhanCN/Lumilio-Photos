import { describe, expect, it, vi } from "vitest";
import { render } from "vitest-browser-react";
import { Button, IconButton } from "@lumilio/ui";

describe("Button", () => {
  it("activates once and reports its variant", async () => {
    const onClick = vi.fn();
    const screen = await render(
      <Button variant="ink" onClick={onClick}>
        Save
      </Button>,
    );
    const button = screen.getByRole("button", { name: "Save" });
    await button.click();
    expect(onClick).toHaveBeenCalledTimes(1);
    await expect.element(button).toHaveAttribute("data-variant", "ink");
    await expect.element(button).toHaveAttribute("type", "button");
  });

  it("keeps its width and ignores a second activation while pending", async () => {
    const onClick = vi.fn();
    const screen = await render(<Button onClick={onClick}>Create album</Button>);
    const idleWidth = screen.getByRole("button").element().getBoundingClientRect().width;

    await screen.rerender(
      <Button onClick={onClick} pending leadingIcon={null}>
        Create album
      </Button>,
    );
    const button = screen.getByRole("button", { name: "Create album" });
    await expect.element(button).toHaveAttribute("aria-busy", "true");
    (button.element() as HTMLButtonElement).click();
    expect(onClick).not.toHaveBeenCalled();
    // The spinner takes the leading slot; with no leading icon the label still fits the idle box.
    expect(button.element().getBoundingClientRect().width).toBeGreaterThanOrEqual(idleWidth);
  });

  it("renders a link through render without button-only attributes", async () => {
    const screen = await render(<Button render={<a href="/albums" />}>Albums</Button>);
    const link = screen.getByRole("link", { name: "Albums" });
    await expect.element(link).toHaveAttribute("href", "/albums");
    await expect.element(link).not.toHaveAttribute("type");
  });
});

describe("IconButton", () => {
  it("is named by its label and reflects pressed", async () => {
    const screen = await render(
      <IconButton label="Favourite" icon={<svg viewBox="0 0 16 16" />} pressed />,
    );
    const button = screen.getByRole("button", { name: "Favourite" });
    await expect.element(button).toHaveAttribute("aria-pressed", "true");
  });

  it("does not type-check without a label", () => {
    // @ts-expect-error an icon-only control requires its accessible name
    const element = <IconButton icon={<svg viewBox="0 0 16 16" />} />;
    expect(element).toBeDefined();
  });
});
