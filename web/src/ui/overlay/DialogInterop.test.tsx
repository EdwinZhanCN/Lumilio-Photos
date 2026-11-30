import { describe, expect, it, vi } from "vitest";
import { render } from "vitest-browser-react";
import { useState } from "react";
import { Dialog, Select } from "@lumilio/ui";

const options = [
  { value: "seven", label: "7 days" },
  { value: "thirty", label: "30 days" },
];

function ShareDialog({ onChange }: { onChange: (value: string) => void }) {
  const [value, setValue] = useState<string | null>("seven");
  return (
    <Dialog open onOpenChange={() => {}} title="Share album">
      <Select
        aria-label="Expires"
        value={value}
        onValueChange={(next) => {
          setValue(next);
          onChange(next);
        }}
        options={options}
      />
    </Dialog>
  );
}

describe("a Select inside a Dialog", () => {
  it("opens above the dialog and can be chosen from with the pointer", async () => {
    const onChange = vi.fn();
    const screen = await render(<ShareDialog onChange={onChange} />);

    await screen.getByRole("combobox", { name: "Expires" }).click();
    const option = screen.getByRole("option", { name: "30 days" });
    await expect.element(option).toBeVisible();

    // The option is the topmost element at its own centre: nothing of the dialog covers it.
    const box = option.element().getBoundingClientRect();
    const top = document.elementFromPoint(box.left + box.width / 2, box.top + box.height / 2);
    expect(option.element().contains(top)).toBe(true);

    await option.click();
    expect(onChange).toHaveBeenLastCalledWith("thirty");
    await expect.element(screen.getByRole("dialog", { name: "Share album" })).toBeVisible();
  });
});
