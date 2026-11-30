import { describe, expect, it, vi } from "vitest";
import { userEvent } from "vitest/browser";
import { render } from "vitest-browser-react";
import { useState } from "react";
import { RadioGroup } from "@lumilio/ui";

const options = [
  { value: "a", label: "Copy", description: "Keep the original." },
  { value: "b", label: "Move" },
  { value: "c", label: "Link", disabled: true },
];

function Controlled({ onChange }: { onChange: (value: string) => void }) {
  const [value, setValue] = useState("a");
  return (
    <RadioGroup
      aria-label="Import mode"
      value={value}
      onValueChange={(next) => {
        setValue(next);
        onChange(next);
      }}
      options={options}
    />
  );
}

describe("RadioGroup", () => {
  it("moves the selection with the arrow keys", async () => {
    const onChange = vi.fn();
    const screen = await render(<Controlled onChange={onChange} />);
    const copy = screen.getByRole("radio", { name: "Copy" });
    await expect.element(copy).toBeChecked();
    (copy.element() as HTMLElement).focus();
    await userEvent.keyboard("{ArrowDown}");
    await expect.element(screen.getByRole("radio", { name: "Move" })).toBeChecked();
    expect(onChange).toHaveBeenLastCalledWith("b");
    await userEvent.keyboard("{ArrowUp}");
    await expect.element(copy).toBeChecked();
  });

  it("is a named group, describes an option, and skips a disabled one", async () => {
    const screen = await render(<Controlled onChange={() => {}} />);
    await expect.element(screen.getByRole("radiogroup", { name: "Import mode" })).toBeVisible();
    await expect
      .element(screen.getByRole("radio", { name: "Copy" }))
      .toHaveAccessibleDescription("Keep the original.");
    await expect
      .element(screen.getByRole("radio", { name: "Link" }))
      .toHaveAttribute("data-disabled");
  });
});
