import { describe, expect, it } from "vitest";
import { userEvent } from "vitest/browser";
import { render } from "vitest-browser-react";
import { useState } from "react";
import { TabPanel, Tabs } from "@lumilio/ui";

const tabs = [
  { value: "all", label: "All", count: 12 },
  { value: "faces", label: "Faces", count: 0 },
  { value: "places", label: "Places", count: 3 },
];

function Demo() {
  const [value, setValue] = useState("all");
  return (
    <>
      <Tabs aria-label="Views" value={value} onValueChange={setValue} tabs={tabs} />
      <TabPanel value="all" active={value}>
        All panel
      </TabPanel>
      <TabPanel value="faces" active={value}>
        Faces panel
      </TabPanel>
      <TabPanel value="places" active={value}>
        Places panel
      </TabPanel>
    </>
  );
}

describe("Tabs", () => {
  it("moves with the arrow keys and renders only the active panel", async () => {
    const screen = await render(<Demo />);
    await expect.element(screen.getByRole("tablist", { name: "Views" })).toBeVisible();
    const all = screen.getByRole("tab", { name: /^All/ });
    await expect.element(all).toHaveAttribute("aria-selected", "true");
    await expect.element(screen.getByRole("tabpanel")).toHaveTextContent("All panel");
    expect(screen.getByText("Faces panel").elements()).toHaveLength(0);
    (all.element() as HTMLElement).focus();
    await userEvent.keyboard("{ArrowRight}");
    await expect.element(screen.getByRole("tab", { name: "Faces" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    await expect.element(screen.getByRole("tabpanel")).toHaveTextContent("Faces panel");
    expect(screen.getByText("All panel").elements()).toHaveLength(0);
  });

  it("wires the panel to its tab and hides a zero count", async () => {
    const screen = await render(<Demo />);
    const panel = screen.getByRole("tabpanel");
    const tab = screen.getByRole("tab", { name: /^All/ });
    await expect.element(panel).toHaveAttribute("aria-labelledby", tab.element().id);
    await expect.element(tab).toHaveTextContent("12");
    await expect.element(screen.getByRole("tab", { name: "Faces" })).not.toHaveTextContent("0");
  });
});
