import "./test-styles";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";
import { userEvent } from "vite-plus/test/browser";
import { render } from "vitest-browser-react";
import { ConfirmDialog } from "@lumilio/ui";

describe("ConfirmDialog", () => {
  it("calls onConfirm once and draws a danger button for the danger tone", async () => {
    const onConfirm = vi.fn();
    const screen = await render(
      <ConfirmDialog
        open
        onOpenChange={vi.fn()}
        title="Delete 12 assets permanently?"
        description="This cannot be undone."
        confirmLabel="Delete 12 assets"
        tone="danger"
        onConfirm={onConfirm}
      />,
    );
    const confirm = screen.getByRole("button", { name: "Delete 12 assets" });
    await expect.element(confirm).toHaveAttribute("data-variant", "danger");
    await confirm.click();
    expect(onConfirm).toHaveBeenCalledTimes(1);
  });

  it("uses the ink button for the default tone", async () => {
    const screen = await render(
      <ConfirmDialog
        open
        onOpenChange={vi.fn()}
        title="Replace?"
        confirmLabel="Replace"
        onConfirm={vi.fn()}
      />,
    );
    await expect
      .element(screen.getByRole("button", { name: "Replace" }))
      .toHaveAttribute("data-variant", "ink");
  });

  it("blocks a second activation and dismissal while pending", async () => {
    const onConfirm = vi.fn();
    const onOpenChange = vi.fn();
    const screen = await render(
      <ConfirmDialog
        open
        onOpenChange={onOpenChange}
        title="Remove?"
        confirmLabel="Remove"
        onConfirm={onConfirm}
        pending
        error={<p>Failed</p>}
      />,
    );
    const confirm = screen.getByRole("button", { name: "Remove" });
    (confirm.element() as HTMLButtonElement).click();
    expect(onConfirm).not.toHaveBeenCalled();
    await userEvent.keyboard("{Escape}");
    await new Promise((resolve) => setTimeout(resolve, 80));
    expect(onOpenChange).not.toHaveBeenCalled();
    expect(document.body.textContent).toContain("Failed");
  });

  it("does not close on a backdrop click", async () => {
    function Host() {
      const [open, setOpen] = useState(true);
      return (
        <ConfirmDialog
          open={open}
          onOpenChange={setOpen}
          title="Sure?"
          confirmLabel="Go"
          onConfirm={vi.fn()}
        />
      );
    }
    const screen = await render(<Host />);
    await expect.element(screen.getByRole("alertdialog")).toBeVisible();
    await userEvent.click(document.body, { position: { x: 4, y: 4 } });
    await new Promise((resolve) => setTimeout(resolve, 80));
    expect(document.querySelector('[role="alertdialog"]')).not.toBeNull();
  });
});
