import { useState } from "react";
import { describe, expect, it } from "vite-plus/test";
import { renderWithProviders } from "@test/render";
import { ValueSlider } from "./ValueSlider";
import "@/styles/App.css";

function Harness() {
  const [value, setValue] = useState(40);
  return (
    <ValueSlider
      label="Exposure"
      value={value}
      defaultValue={0}
      min={-100}
      max={100}
      step={1}
      onChange={setValue}
    />
  );
}

describe("ValueSlider", () => {
  it("shows its value as a number and resets to the default on double-click", async () => {
    const screen = await renderWithProviders(<Harness />, { router: false });
    const field = screen.getByRole("spinbutton", { name: "Exposure" });
    await expect.element(field).toHaveValue(40);

    await screen.getByText("Exposure", { exact: true }).dblClick();
    await expect.element(field).toHaveValue(0);
  });

  it("takes a typed value and keeps it inside the range", async () => {
    const screen = await renderWithProviders(<Harness />, { router: false });
    const field = screen.getByRole("spinbutton", { name: "Exposure" });
    await field.fill("250");
    await expect.element(field).toHaveValue(100);
  });
});
