import { describe, expect, it } from "vitest";
import { render } from "vitest-browser-react";
import { userEvent } from "vitest/browser";
import { Disclosure } from "@lumilio/ui";

describe("Disclosure", () => {
  it("opens and closes by click with its content hidden when closed", async () => {
    const screen = await render(<Disclosure title="Details">Hidden body</Disclosure>);
    expect(screen.container.textContent).not.toContain("Hidden body");
    const trigger = screen.getByRole("button", { name: "Details" });
    await trigger.click();
    await expect.element(screen.getByText("Hidden body")).toBeVisible();
    await trigger.click();
    await expect.poll(() => screen.container.textContent).not.toContain("Hidden body");
  });

  it("toggles from the keyboard", async () => {
    const screen = await render(<Disclosure title="Details">Hidden body</Disclosure>);
    (screen.getByRole("button", { name: "Details" }).element() as HTMLElement).focus();
    await userEvent.keyboard("{Enter}");
    await expect.element(screen.getByText("Hidden body")).toBeVisible();
  });
});
