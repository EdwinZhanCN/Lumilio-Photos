import { useState } from "react";
import { describe, expect, it, vi } from "vite-plus/test";
import { userEvent } from "vite-plus/test/browser";
import { renderWithProviders } from "@test/render";
import { Modal } from "./Modal";

async function renderModal(props: Partial<Parameters<typeof Modal>[0]> = {}) {
  const onClose = vi.fn();
  const screen = await renderWithProviders(
    <Modal open onClose={onClose} title="Backup Location" {...props}>
      <p>Body content</p>
    </Modal>,
  );
  return { onClose, screen };
}

describe("Modal", () => {
  it("renders a native dialog labelled by its title", async () => {
    const { screen } = await renderModal();

    const dialog = screen.getByRole("dialog", { name: "Backup Location" });
    await expect.element(dialog).toBeVisible();
    // The dialog role and the accessible name come from the <dialog> element
    // plus aria-labelledby, not from a hand-rolled container div.
    await expect.element(dialog).toHaveAttribute("open");
    await expect.element(screen.getByText("Body content")).toBeVisible();
  });

  it("moves focus into the dialog", async () => {
    const { screen } = await renderModal();
    const dialog = screen.getByRole("dialog", { name: "Backup Location" });

    await expect.element(dialog).toBeVisible();
    expect(dialog.element().contains(document.activeElement)).toBe(true);
  });

  it("closes on Escape", async () => {
    const { onClose } = await renderModal();
    await userEvent.keyboard("{Escape}");
    await vi.waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
  });

  it("does not close on Escape when dismissal is disabled", async () => {
    const { onClose } = await renderModal({ dismissable: false });
    await userEvent.keyboard("{Escape}");
    // Give the browser a turn to deliver a cancel event before asserting.
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(onClose).not.toHaveBeenCalled();
  });

  it("closes on a backdrop click but not on a click inside the box", async () => {
    const { onClose, screen } = await renderModal();
    const dialog = screen.getByRole("dialog", { name: "Backup Location" });
    await expect.element(dialog).toBeVisible();

    await screen.getByText("Body content").click();
    expect(onClose).not.toHaveBeenCalled();

    // A click that lands on the dialog element itself (outside modal-box) is
    // the backdrop click.
    dialog.element().dispatchEvent(new MouseEvent("click", { bubbles: true }));
    await vi.waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
  });

  it("mounts children only while open", async () => {
    const screen = await renderWithProviders(
      <Modal open={false} onClose={vi.fn()} title="Closed">
        <p>Body content</p>
      </Modal>,
    );

    expect(screen.container.textContent).not.toContain("Body content");
  });

  it("keeps the dialog open on a backdrop click when dismissal is disabled", async () => {
    const { onClose, screen } = await renderModal({ dismissable: false });
    const dialog = screen.getByRole("dialog", { name: "Backup Location" });
    await expect.element(dialog).toBeVisible();

    dialog.element().dispatchEvent(new MouseEvent("click", { bubbles: true }));
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(onClose).not.toHaveBeenCalled();
    await expect.element(dialog).toBeVisible();
  });

  it("mounts children when it opens and unmounts them when it closes", async () => {
    function Harness() {
      const [open, setOpen] = useState(false);
      return (
        <>
          <button type="button" onClick={() => setOpen(true)}>
            Open settings
          </button>
          <Modal open={open} onClose={() => setOpen(false)} title="Backup Location">
            <input aria-label="Path" />
          </Modal>
        </>
      );
    }
    const screen = await renderWithProviders(<Harness />);
    expect(screen.container.querySelector("input")).toBeNull();

    await screen.getByRole("button", { name: "Open settings" }).click();
    await expect.element(screen.getByRole("dialog", { name: "Backup Location" })).toBeVisible();
    expect(screen.getByRole("textbox", { name: "Path" }).element()).toBeTruthy();

    await userEvent.keyboard("{Escape}");
    await vi.waitFor(() => expect(document.querySelector("dialog")).toBeNull());
    expect(document.querySelector("input")).toBeNull();
  });

  // Behaviour the replacement Dialog must have: when the dialog closes, focus
  // returns to the control that opened it. The current Modal unmounts its
  // <dialog> without calling close(), so the browser has nothing to restore
  // and focus falls to <body>.
  it.fails("returns focus to the opener when it closes (gap: not restored today)", async () => {
    function Harness() {
      const [open, setOpen] = useState(false);
      return (
        <>
          <button type="button" onClick={() => setOpen(true)}>
            Open settings
          </button>
          <Modal open={open} onClose={() => setOpen(false)} title="Backup Location">
            <p>Body content</p>
          </Modal>
        </>
      );
    }
    const screen = await renderWithProviders(<Harness />);
    const opener = screen.getByRole("button", { name: "Open settings" });

    await opener.click();
    await expect.element(screen.getByRole("dialog", { name: "Backup Location" })).toBeVisible();
    await userEvent.keyboard("{Escape}");
    await vi.waitFor(() => expect(document.querySelector("dialog")).toBeNull());

    expect(document.activeElement).toBe(opener.element());
  });

  // A modal opened from a modal is the real nesting case: the inner dialog is
  // opened after the outer one, so it is the top layer and owns Escape.
  async function renderNested({ innerDismissable }: { innerDismissable: boolean }) {
    const closeOuter = vi.fn();
    const closeInner = vi.fn();
    function Harness() {
      const [innerOpen, setInnerOpen] = useState(false);
      return (
        <Modal open onClose={closeOuter} title="Outer">
          <button type="button" onClick={() => setInnerOpen(true)}>
            Open inner
          </button>
          <Modal
            open={innerOpen}
            onClose={() => {
              closeInner();
              setInnerOpen(false);
            }}
            title="Inner"
            dismissable={innerDismissable}
          >
            <p>Inner body</p>
          </Modal>
        </Modal>
      );
    }
    const screen = await renderWithProviders(<Harness />);
    await screen.getByRole("button", { name: "Open inner" }).click();
    await vi.waitFor(() => expect(document.querySelectorAll("dialog[open]")).toHaveLength(2));
    return { closeOuter, closeInner };
  }

  it("closes the top dialog when Escape is pressed over a nested modal", async () => {
    const { closeInner } = await renderNested({ innerDismissable: true });

    await userEvent.keyboard("{Escape}");

    await vi.waitFor(() => expect(closeInner).toHaveBeenCalledTimes(1));
  });

  // Behaviour the replacement Dialog must have: Escape closes the top layer
  // only. Today the inner <dialog> is a React child of the outer one, and
  // React bubbles the inner `cancel` event through the component tree, so the
  // outer onCancel runs too and the outer modal asks to close with it.
  it.fails("leaves the outer modal open after Escape closes the inner (gap: cancel bubbles)", async () => {
    const { closeOuter, closeInner } = await renderNested({ innerDismissable: true });

    await userEvent.keyboard("{Escape}");

    await vi.waitFor(() => expect(closeInner).toHaveBeenCalledTimes(1));
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(closeOuter).not.toHaveBeenCalled();
    expect(document.querySelectorAll("dialog[open]")).toHaveLength(1);
  });

  // Same gap: the non-dismissable inner modal holds, but the bubbled cancel
  // still reaches the outer modal's onCancel and closes it.
  it.fails("holds a non-dismissable inner modal without closing the outer one (gap: cancel bubbles)", async () => {
    const { closeOuter, closeInner } = await renderNested({ innerDismissable: false });

    await userEvent.keyboard("{Escape}");
    await new Promise((resolve) => setTimeout(resolve, 50));

    expect(closeInner).not.toHaveBeenCalled();
    expect(closeOuter).not.toHaveBeenCalled();
    expect(document.querySelectorAll("dialog[open]")).toHaveLength(2);
  });
});
