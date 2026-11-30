import { describe, expect, it, vi } from "vitest";
import { userEvent } from "vitest/browser";
import { render } from "vitest-browser-react";
import { InlineEdit } from "@lumilio/ui";

describe("InlineEdit", () => {
  it("commits on Enter", async () => {
    const onCommit = vi.fn();
    const screen = await render(
      <InlineEdit aria-label="Album name" value="Trip" onCommit={onCommit} />,
    );
    await screen.getByRole("button", { name: "Album name" }).click();
    const input = screen.getByRole("textbox", { name: "Album name" });
    await expect.element(input).toHaveFocus();
    await userEvent.fill(input, "Trip 2024");
    await userEvent.keyboard("{Enter}");
    expect(onCommit).toHaveBeenCalledWith("Trip 2024");
    await expect.element(screen.getByRole("button", { name: "Album name" })).toBeVisible();
  });

  it("opens with F2, cancels on Escape, and commits on blur", async () => {
    const onCommit = vi.fn();
    const screen = await render(
      <>
        <InlineEdit aria-label="Name" value="Trip" onCommit={onCommit} />
        <button type="button">Elsewhere</button>
      </>,
    );
    (screen.getByRole("button", { name: "Name" }).element() as HTMLElement).focus();
    await userEvent.keyboard("{F2}");
    const input = screen.getByRole("textbox", { name: "Name" });
    await userEvent.fill(input, "Changed");
    await userEvent.keyboard("{Escape}");
    expect(onCommit).not.toHaveBeenCalled();
    await expect.element(screen.getByRole("button", { name: "Name" })).toBeVisible();

    await screen.getByRole("button", { name: "Name" }).click();
    await userEvent.fill(screen.getByRole("textbox", { name: "Name" }), "Blurred");
    await screen.getByRole("button", { name: "Elsewhere" }).click();
    expect(onCommit).toHaveBeenCalledWith("Blurred");
  });

  it("keeps editing and shows the message when validation fails", async () => {
    const onCommit = vi.fn();
    const screen = await render(
      <InlineEdit
        aria-label="Name"
        value="Trip"
        onCommit={onCommit}
        validate={(next) => (next.trim() ? null : "Name cannot be empty.")}
      />,
    );
    await screen.getByRole("button", { name: "Name" }).click();
    await userEvent.fill(screen.getByRole("textbox", { name: "Name" }), "  ");
    await userEvent.keyboard("{Enter}");
    expect(onCommit).not.toHaveBeenCalled();
    await expect.element(screen.getByText("Name cannot be empty.")).toBeVisible();
    await expect
      .element(screen.getByRole("textbox", { name: "Name" }))
      .toHaveAttribute("aria-invalid", "true");
  });

  it("is disabled with a spinner while pending and shows a rejection inline", async () => {
    let settle: (error?: Error) => void = () => {};
    const onCommit = vi.fn(
      () =>
        new Promise<void>((resolve, reject) => {
          settle = (error) => (error ? reject(error) : resolve());
        }),
    );
    const screen = await render(<InlineEdit aria-label="Name" value="Trip" onCommit={onCommit} />);
    await screen.getByRole("button", { name: "Name" }).click();
    const input = screen.getByRole("textbox", { name: "Name" });
    await userEvent.fill(input, "Next");
    await userEvent.keyboard("{Enter}");
    await expect.element(input).toBeDisabled();
    await expect.element(screen.getByRole("status")).toBeVisible();
    expect(onCommit).toHaveBeenCalledTimes(1);
    settle(new Error("Could not save."));
    await expect.element(screen.getByText("Could not save.")).toBeVisible();
    await expect.element(input).toBeEnabled();
    await expect.element(input).toHaveValue("Next");
  });

  it("keeps the same height in display and edit mode", async () => {
    const screen = await render(<InlineEdit aria-label="Name" value="Trip" onCommit={() => {}} />);
    const display = screen.getByRole("button", { name: "Name" });
    const before = display.element().getBoundingClientRect().height;
    await display.click();
    const input = screen.getByRole("textbox", { name: "Name" });
    const after = (input.element().parentElement as HTMLElement).getBoundingClientRect().height;
    expect(after).toBe(before);
  });
});
