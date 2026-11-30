import "./test-styles";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";
import { userEvent } from "vite-plus/test/browser";
import { render } from "vitest-browser-react";
import { Button, ConfirmDialog, Dialog, type DialogProps } from "@lumilio/ui";

function Harness(props: Partial<DialogProps> & { nested?: boolean }) {
  const [open, setOpen] = useState(false);
  const [confirm, setConfirm] = useState(false);
  const { nested, ...rest } = props;
  return (
    <>
      <Button onClick={() => setOpen(true)}>Open</Button>
      <Dialog open={open} onOpenChange={setOpen} title="New album" {...rest}>
        <input aria-label="Name" />
        <p>Body content</p>
        {nested ? <Button onClick={() => setConfirm(true)}>Ask</Button> : null}
        {nested ? (
          <ConfirmDialog
            open={confirm}
            onOpenChange={setConfirm}
            title="Discard?"
            confirmLabel="Discard"
            onConfirm={() => setConfirm(false)}
          />
        ) : null}
      </Dialog>
    </>
  );
}

const dialogs = () => document.querySelectorAll('[role="dialog"], [role="alertdialog"]');
const settle = () => new Promise((resolve) => setTimeout(resolve, 80));

describe("Dialog", () => {
  it("mounts children only while open, moves focus in and returns it to the trigger", async () => {
    const screen = await render(<Harness />);
    expect(document.body.textContent).not.toContain("Body content");

    const trigger = screen.getByRole("button", { name: "Open" });
    await trigger.click();
    const dialog = screen.getByRole("dialog", { name: "New album" });
    await expect.element(dialog).toBeVisible();
    await vi.waitFor(() => expect(dialog.element().contains(document.activeElement)).toBe(true));

    await userEvent.keyboard("{Escape}");
    await vi.waitFor(() => expect(dialogs()).toHaveLength(0));
    await vi.waitFor(() => expect(document.activeElement).toBe(trigger.element()));
    expect(document.body.textContent).not.toContain("Body content");
  });

  it("closes only the top layer on Escape", async () => {
    const screen = await render(<Harness nested />);
    await screen.getByRole("button", { name: "Open" }).click();
    await screen.getByRole("button", { name: "Ask" }).click();
    await expect.element(screen.getByRole("alertdialog", { name: "Discard?" })).toBeVisible();

    await userEvent.keyboard("{Escape}");
    await vi.waitFor(() => expect(document.querySelector('[role="alertdialog"]')).toBeNull());
    await settle();
    await expect.element(screen.getByRole("dialog", { name: "New album" })).toBeVisible();

    await userEvent.keyboard("{Escape}");
    await vi.waitFor(() => expect(dialogs()).toHaveLength(0));
  });

  it("holds against Escape, the backdrop, and Close when dismissible is false", async () => {
    const screen = await render(<Harness dismissible={false} />);
    await screen.getByRole("button", { name: "Open" }).click();
    await expect.element(screen.getByRole("dialog")).toBeVisible();
    expect(screen.getByRole("button", { name: "Close" }).elements()).toHaveLength(0);

    await userEvent.keyboard("{Escape}");
    await userEvent.click(document.body, { position: { x: 4, y: 4 } });
    await settle();
    expect(dialogs()).toHaveLength(1);
  });

  it("dismisses on a backdrop click when dismissible", async () => {
    const screen = await render(<Harness />);
    await screen.getByRole("button", { name: "Open" }).click();
    await expect.element(screen.getByRole("dialog")).toBeVisible();
    await userEvent.click(document.body, { position: { x: 4, y: 4 } });
    await vi.waitFor(() => expect(dialogs()).toHaveLength(0));
  });

  it("blocks dismissal while the primary action is pending", async () => {
    const screen = await render(
      <Harness primaryAction={{ label: "Create", pending: true, onClick: vi.fn() }} />,
    );
    await screen.getByRole("button", { name: "Open" }).click();
    await expect.element(screen.getByRole("dialog")).toBeVisible();

    await userEvent.keyboard("{Escape}");
    await settle();
    expect(dialogs()).toHaveLength(1);
    await expect.element(screen.getByRole("button", { name: "Cancel" })).toBeDisabled();
    await expect
      .element(screen.getByRole("button", { name: "Create" }))
      .toHaveAttribute("aria-busy", "true");
  });

  it("renders the error inside and orders the footer secondary, Cancel, primary", async () => {
    const screen = await render(
      <Harness
        error={<p>Could not create</p>}
        secondaryAction={{ label: "Back" }}
        primaryAction={{ label: "Create" }}
        step={{ current: 2, total: 4 }}
      />,
    );
    await screen.getByRole("button", { name: "Open" }).click();
    const dialog = screen.getByRole("dialog");
    await expect.element(dialog).toBeVisible();
    expect(dialog.element().textContent).toContain("Could not create");
    expect(dialog.element().textContent).toContain("Step 2 of 4");

    const names = [...dialog.element().querySelectorAll("footer button")].map((b) => b.textContent);
    expect(names).toEqual(["Back", "Cancel", "Create"]);
  });

  it("wires the primary action as a submit button for a form in the body", async () => {
    const onSubmit = vi.fn((event: { preventDefault: () => void }) => event.preventDefault());
    const screen = await render(
      <Dialog
        open
        onOpenChange={vi.fn()}
        title="Rename"
        primaryAction={{ label: "Save", form: "rename-form" }}
      >
        <form id="rename-form" onSubmit={onSubmit}>
          <input aria-label="Name" />
        </form>
      </Dialog>,
    );
    const save = screen.getByRole("button", { name: "Save" });
    await expect.element(save).toHaveAttribute("type", "submit");
    await expect.element(save).toHaveAttribute("form", "rename-form");
    await save.click();
    expect(onSubmit).toHaveBeenCalledTimes(1);
  });

  it("omits the footer without a primary action when Cancel is hidden", async () => {
    const screen = await render(<Dialog open onOpenChange={vi.fn()} title="Info" hideCancel />);
    await expect.element(screen.getByRole("dialog")).toBeVisible();
    expect(document.querySelector("footer")).toBeNull();
  });
});
