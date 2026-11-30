import { describe, expect, it, vi } from "vitest";
import { userEvent } from "vitest/browser";
import { render } from "vitest-browser-react";
import { useState } from "react";
import { Slider } from "@lumilio/ui";

function Controlled({ onChange }: { onChange: (value: number) => void }) {
  const [value, setValue] = useState(20);
  return (
    <Slider
      aria-label="Zoom"
      value={value}
      min={0}
      max={100}
      step={5}
      onValueChange={(next) => {
        setValue(next);
        onChange(next);
      }}
    />
  );
}

describe("Slider", () => {
  it("steps with the keyboard and reports the value", async () => {
    const onChange = vi.fn();
    const screen = await render(<Controlled onChange={onChange} />);
    const thumb = screen.getByRole("slider", { name: "Zoom" });
    await expect.element(thumb).toHaveAttribute("aria-valuenow", "20");
    (thumb.element() as HTMLElement).focus();
    await userEvent.keyboard("{ArrowRight}");
    expect(onChange).toHaveBeenLastCalledWith(25);
    await expect.element(thumb).toHaveAttribute("aria-valuenow", "25");
    await userEvent.keyboard("{ArrowLeft}{ArrowLeft}");
    await expect.element(thumb).toHaveAttribute("aria-valuenow", "15");
  });

  it("does not move while disabled", async () => {
    const screen = await render(<Slider aria-label="Locked" defaultValue={10} disabled />);
    await expect.element(screen.getByRole("slider", { name: "Locked" })).toBeDisabled();
  });
});
