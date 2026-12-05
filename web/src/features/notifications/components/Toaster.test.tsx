import { useState } from "react";
import { toast } from "sonner";
import { describe, expect, it, vi } from "vite-plus/test";
import { Dialog } from "@lumilio/ui";
import { renderWithProviders } from "@test/render";
import { Toaster } from "./Toaster";

function Harness() {
  const [open, setOpen] = useState(true);
  return (
    <>
      <Dialog open={open} onOpenChange={setOpen} title="A dialog">
        <p>Dialog body</p>
      </Dialog>
      <Toaster />
    </>
  );
}

describe("Toaster", () => {
  it("shows a toast and its action above an open dialog", async () => {
    const onUndo = vi.fn();
    const screen = await renderWithProviders(<Harness />, { router: false });
    await expect.element(screen.getByText("Dialog body")).toBeVisible();

    toast("Moved to Trash", { action: { label: "Undo", onClick: onUndo } });

    await expect.element(screen.getByText("Moved to Trash")).toBeVisible();
    await screen.getByRole("button", { name: "Undo" }).click();
    expect(onUndo).toHaveBeenCalledOnce();
  });
});
