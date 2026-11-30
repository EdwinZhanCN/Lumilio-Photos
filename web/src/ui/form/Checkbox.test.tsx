import { describe, expect, it, vi } from "vitest";
import { userEvent } from "vitest/browser";
import { render } from "vitest-browser-react";
import { useState } from "react";
import { Checkbox } from "@lumilio/ui";

function Controlled({ onChange }: { onChange: (checked: boolean) => void }) {
  const [checked, setChecked] = useState(false);
  return (
    <Checkbox
      label="Keep originals"
      description="Files stay where they are."
      checked={checked}
      onCheckedChange={(next) => {
        setChecked(next);
        onChange(next);
      }}
    />
  );
}

describe("Checkbox", () => {
  it("toggles by click and by Space and reports it", async () => {
    const onChange = vi.fn();
    const screen = await render(<Controlled onChange={onChange} />);
    const box = screen.getByRole("checkbox", { name: "Keep originals" });
    await expect.element(box).not.toBeChecked();
    await box.click();
    await expect.element(box).toBeChecked();
    expect(onChange).toHaveBeenLastCalledWith(true);
    (box.element() as HTMLElement).focus();
    await userEvent.keyboard(" ");
    await expect.element(box).not.toBeChecked();
    expect(onChange).toHaveBeenLastCalledWith(false);
  });

  it("toggles from its label text and exposes the description", async () => {
    const onChange = vi.fn();
    const screen = await render(<Controlled onChange={onChange} />);
    await screen.getByText("Keep originals").click();
    expect(onChange).toHaveBeenLastCalledWith(true);
    const box = screen.getByRole("checkbox", { name: "Keep originals" });
    await expect.element(box).toHaveAccessibleDescription("Files stay where they are.");
  });

  it("reports the indeterminate state and a disabled box ignores clicks", async () => {
    const onChange = vi.fn();
    const screen = await render(
      <>
        <Checkbox aria-label="Some" indeterminate />
        <Checkbox aria-label="Off" disabled onCheckedChange={onChange} />
      </>,
    );
    await expect.element(screen.getByRole("checkbox", { name: "Some" })).toHaveAttribute(
      "aria-checked",
      "mixed",
    );
    (screen.getByRole("checkbox", { name: "Off" }).element() as HTMLElement).click();
    expect(onChange).not.toHaveBeenCalled();
  });

  it("does not type-check without a name", () => {
    // @ts-expect-error a checkbox without a label requires aria-label
    const element = <Checkbox checked />;
    expect(element).toBeDefined();
  });
});
