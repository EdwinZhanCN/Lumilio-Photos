import { describe, expect, it, vi } from "vitest";
import { userEvent } from "vitest/browser";
import { render } from "vitest-browser-react";
import { useState } from "react";
import { Combobox } from "@lumilio/ui";

const options = [
  { value: "ada", label: "Ada Lovelace" },
  { value: "alan", label: "Alan Turing" },
  { value: "grace", label: "Grace Hopper" },
];

function Single() {
  const [value, setValue] = useState<string | null>(null);
  return (
    <Combobox
      aria-label="Person"
      value={value}
      onValueChange={setValue}
      options={options}
      emptyText="Nobody here"
    />
  );
}

function Multiple({ onChange }: { onChange?: (value: string[]) => void }) {
  const [value, setValue] = useState<string[]>(["ada"]);
  return (
    <Combobox
      multiple
      aria-label="People"
      value={value}
      onValueChange={(next) => {
        setValue(next);
        onChange?.(next);
      }}
      options={options}
    />
  );
}

describe("Combobox", () => {
  it("filters while typing and shows the empty text", async () => {
    const screen = await render(<Single />);
    const input = screen.getByRole("combobox", { name: "Person" });
    await input.click();
    await userEvent.keyboard("gra");
    await expect.element(screen.getByRole("option", { name: "Grace Hopper" })).toBeVisible();
    expect(screen.getByRole("option", { name: "Ada Lovelace" }).elements()).toHaveLength(0);
    await userEvent.keyboard("zzz");
    await expect.element(screen.getByText("Nobody here")).toBeVisible();
  });

  it("chooses an option with the keyboard and shows it in the input", async () => {
    const screen = await render(<Single />);
    const input = screen.getByRole("combobox", { name: "Person" });
    await input.click();
    await userEvent.keyboard("tur{ArrowDown}{Enter}");
    await expect.element(input).toHaveValue("Alan Turing");
  });

  it("leaves filtering to the caller when onInputValueChange is supplied", async () => {
    const onInput = vi.fn();
    const screen = await render(
      <Combobox aria-label="Remote" options={options} onInputValueChange={onInput} loading />,
    );
    const input = screen.getByRole("combobox", { name: "Remote" });
    await expect.element(screen.getByRole("status", { name: "Loading" })).toBeInTheDocument();
    await input.click();
    await userEvent.keyboard("zz");
    expect(onInput).toHaveBeenCalled();
    await expect.element(screen.getByRole("option", { name: "Ada Lovelace" })).toBeVisible();
  });

  it("adds and removes chips in multiple mode", async () => {
    const onChange = vi.fn();
    const screen = await render(<Multiple onChange={onChange} />);
    await expect.element(screen.getByText("Ada Lovelace")).toBeVisible();
    const input = screen.getByRole("combobox", { name: "People" });
    await input.click();
    await userEvent.keyboard("grace{ArrowDown}{Enter}");
    expect(onChange).toHaveBeenLastCalledWith(["ada", "grace"]);
    await expect.element(screen.getByRole("button", { name: "Clear Grace Hopper" })).toBeVisible();
    await screen.getByRole("button", { name: "Clear Ada Lovelace" }).click();
    expect(onChange).toHaveBeenLastCalledWith(["grace"]);
  });
});
