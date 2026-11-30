import { describe, expect, it, vi } from "vitest";
import { userEvent } from "vitest/browser";
import { render } from "vitest-browser-react";
import { useState } from "react";
import { Select } from "@lumilio/ui";

const options = [
  { value: "grid", label: "Grid" },
  { value: "list", label: "List" },
  { value: "map", label: "Map", disabled: true },
  { value: "year", label: "Years" },
];

function Controlled({ onChange }: { onChange: (value: string) => void }) {
  const [value, setValue] = useState<string | null>(null);
  return (
    <Select
      aria-label="Layout"
      placeholder="Choose a layout"
      value={value}
      onValueChange={(next) => {
        setValue(next);
        onChange(next);
      }}
      options={options}
    />
  );
}

describe("Select", () => {
  it("opens, chooses with arrows and Enter, and shows the chosen label", async () => {
    const onChange = vi.fn();
    const screen = await render(<Controlled onChange={onChange} />);
    const trigger = screen.getByRole("combobox", { name: "Layout" });
    await expect.element(trigger).toHaveTextContent("Choose a layout");
    await trigger.click();
    await expect.element(screen.getByRole("option", { name: "Grid" })).toBeVisible();
    await userEvent.keyboard("{ArrowDown}{ArrowDown}{Enter}");
    expect(onChange).toHaveBeenLastCalledWith("list");
    await expect.element(trigger).toHaveTextContent("List");
  });

  it("returns focus to the trigger on Escape", async () => {
    const screen = await render(<Controlled onChange={() => {}} />);
    const trigger = screen.getByRole("combobox", { name: "Layout" });
    await trigger.click();
    await expect.element(screen.getByRole("option", { name: "Grid" })).toBeVisible();
    await userEvent.keyboard("{Escape}");
    await expect.element(screen.getByRole("option", { name: "Grid" })).not.toBeInTheDocument();
    await expect.element(trigger).toHaveFocus();
  });

  it("marks the selected option", async () => {
    const screen = await render(
      <Select aria-label="Layout" defaultValue="year" options={options} />,
    );
    await screen.getByRole("combobox", { name: "Layout" }).click();
    await expect
      .element(screen.getByRole("option", { name: "Years" }))
      .toHaveAttribute("aria-selected", "true");
  });
});
