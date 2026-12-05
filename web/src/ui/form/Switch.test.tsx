import { describe, expect, it, vi } from "vitest";
import { userEvent } from "vitest/browser";
import { render } from "vitest-browser-react";
import { useState } from "react";
import { Switch } from "@lumilio/ui";

function Controlled({ onChange }: { onChange: (checked: boolean) => void }) {
  const [checked, setChecked] = useState(false);
  return (
    <Switch
      label="Auto backup"
      checked={checked}
      onCheckedChange={(next) => {
        setChecked(next);
        onChange(next);
      }}
    />
  );
}

describe("Switch", () => {
  it("toggles by click and by Space and reports it", async () => {
    const onChange = vi.fn();
    const screen = await render(<Controlled onChange={onChange} />);
    const toggle = screen.getByRole("switch", { name: "Auto backup" });
    await expect.element(toggle).not.toBeChecked();
    (toggle.element() as HTMLElement).click();
    await expect.element(toggle).toBeChecked();
    expect(onChange).toHaveBeenLastCalledWith(true);
    (toggle.element() as HTMLElement).focus();
    await userEvent.keyboard(" ");
    await expect.element(toggle).not.toBeChecked();
    expect(onChange).toHaveBeenLastCalledWith(false);
  });

  it("ignores activation while disabled", async () => {
    const onChange = vi.fn();
    const screen = await render(<Switch aria-label="Locked" disabled onCheckedChange={onChange} />);
    const toggle = screen.getByRole("switch", { name: "Locked" });
    await expect.element(toggle).toHaveAttribute("data-disabled");
    (toggle.element() as HTMLElement).click();
    expect(onChange).not.toHaveBeenCalled();
  });
});
