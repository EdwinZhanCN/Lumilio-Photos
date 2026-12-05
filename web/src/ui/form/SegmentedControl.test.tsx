import { describe, expect, it, vi } from "vitest";
import { userEvent } from "vitest/browser";
import { render } from "vitest-browser-react";
import { useState } from "react";
import { SegmentedControl } from "@lumilio/ui";

const options = [
  { value: "grid", label: "Grid" },
  { value: "list", label: "List" },
  { value: "map", label: "Map" },
];

function Controlled({ onChange }: { onChange: (value: string) => void }) {
  const [value, setValue] = useState("grid");
  return (
    <SegmentedControl
      aria-label="Layout"
      value={value}
      onValueChange={(next) => {
        setValue(next);
        onChange(next);
      }}
      options={options}
    />
  );
}

describe("SegmentedControl", () => {
  it("has exactly one selected segment and arrow keys move it", async () => {
    const onChange = vi.fn();
    const screen = await render(<Controlled onChange={onChange} />);
    await expect.element(screen.getByRole("radiogroup", { name: "Layout" })).toBeVisible();
    const grid = screen.getByRole("radio", { name: "Grid" });
    await expect.element(grid).toBeChecked();
    (grid.element() as HTMLElement).focus();
    await userEvent.keyboard("{ArrowRight}");
    await expect.element(screen.getByRole("radio", { name: "List" })).toBeChecked();
    await expect.element(grid).not.toBeChecked();
    expect(onChange).toHaveBeenLastCalledWith("list");
    await userEvent.keyboard("{ArrowLeft}");
    await expect.element(grid).toBeChecked();
    expect(screen.getByRole("radio", { checked: true }).elements()).toHaveLength(1);
  });

  it("selects by click", async () => {
    const screen = await render(<Controlled onChange={() => {}} />);
    await screen.getByRole("radio", { name: "Map" }).click();
    await expect.element(screen.getByRole("radio", { name: "Map" })).toBeChecked();
  });
});
