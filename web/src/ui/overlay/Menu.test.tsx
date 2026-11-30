import "./test-styles";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";
import { userEvent } from "vite-plus/test/browser";
import { render } from "vitest-browser-react";
import {
  Button,
  Dialog,
  Menu,
  MenuCheckboxItem,
  MenuItem,
  MenuRadioGroup,
  MenuRadioItem,
  MenuSeparator,
  MenuSub,
} from "@lumilio/ui";

const highlighted = () =>
  document.querySelector('[role="menuitem"][data-highlighted]')?.textContent;
const menuOpen = () => document.querySelector('[role="menu"]') !== null;

function Sample({ onRename = vi.fn() }: { onRename?: () => void }) {
  return (
    <Menu trigger={<Button>Actions</Button>}>
      <MenuItem onSelect={onRename}>Rename</MenuItem>
      <MenuItem disabled>Archive</MenuItem>
      <MenuItem>Share</MenuItem>
      <MenuSeparator />
      <MenuItem danger>Delete</MenuItem>
    </Menu>
  );
}

describe("Menu", () => {
  it("opens from the trigger, moves with arrows, skips disabled items, and selects with Enter", async () => {
    const onRename = vi.fn();
    const screen = await render(<Sample onRename={onRename} />);
    const trigger = screen.getByRole("button", { name: "Actions" });
    await trigger.click();
    await expect.element(screen.getByRole("menu")).toBeVisible();

    await userEvent.keyboard("{ArrowDown}");
    await vi.waitFor(() => expect(highlighted()).toBe("Rename"));
    await userEvent.keyboard("{ArrowDown}");
    await vi.waitFor(() => expect(highlighted()).toBe("Share"));

    await userEvent.keyboard("{ArrowUp}");
    await vi.waitFor(() => expect(highlighted()).toBe("Rename"));
    await userEvent.keyboard("{Enter}");
    await vi.waitFor(() => expect(onRename).toHaveBeenCalledTimes(1));
    await vi.waitFor(() => expect(menuOpen()).toBe(false));
  });

  it("jumps by typeahead", async () => {
    const screen = await render(<Sample />);
    await screen.getByRole("button", { name: "Actions" }).click();
    await expect.element(screen.getByRole("menu")).toBeVisible();
    await userEvent.keyboard("{ArrowDown}");
    await userEvent.keyboard("d");
    await vi.waitFor(() => expect(highlighted()).toBe("Delete"));
  });

  it("closes on Escape and returns focus to the trigger", async () => {
    const screen = await render(<Sample />);
    const trigger = screen.getByRole("button", { name: "Actions" });
    await trigger.click();
    await expect.element(screen.getByRole("menu")).toBeVisible();
    await userEvent.keyboard("{Escape}");
    await vi.waitFor(() => expect(menuOpen()).toBe(false));
    await vi.waitFor(() => expect(document.activeElement).toBe(trigger.element()));
  });

  it("renders checkbox, radio, and submenu items", async () => {
    function Kinds() {
      const [checked, setChecked] = useState(false);
      const [sort, setSort] = useState("name");
      return (
        <Menu trigger={<Button>View</Button>}>
          <MenuCheckboxItem checked={checked} onCheckedChange={setChecked}>
            Show hidden
          </MenuCheckboxItem>
          <MenuRadioGroup value={sort} onValueChange={setSort}>
            <MenuRadioItem value="name">Name</MenuRadioItem>
            <MenuRadioItem value="date">Date</MenuRadioItem>
          </MenuRadioGroup>
          <MenuSub label="Move to">
            <MenuItem>Family</MenuItem>
          </MenuSub>
        </Menu>
      );
    }
    const screen = await render(<Kinds />);
    await screen.getByRole("button", { name: "View" }).click();
    await screen.getByRole("menuitemcheckbox", { name: "Show hidden" }).click();
    await expect
      .element(screen.getByRole("menuitemcheckbox", { name: "Show hidden" }))
      .toHaveAttribute("aria-checked", "true");
    await screen.getByRole("menuitemradio", { name: "Date" }).click();
    await expect
      .element(screen.getByRole("menuitemradio", { name: "Date" }))
      .toHaveAttribute("aria-checked", "true");
    await expect.element(screen.getByRole("menuitem", { name: "Move to" })).toBeVisible();
  });

  it("opens above a Dialog and stays clickable", async () => {
    const onPick = vi.fn();
    const screen = await render(
      <Dialog open onOpenChange={vi.fn()} title="Details">
        <Menu trigger={<Button>Inner</Button>}>
          <MenuItem onSelect={onPick}>Pick</MenuItem>
        </Menu>
      </Dialog>,
    );
    await screen.getByRole("button", { name: "Inner" }).click();
    const item = screen.getByRole("menuitem", { name: "Pick" });
    await expect.element(item).toBeVisible();

    const rect = item.element().getBoundingClientRect();
    const hit = document.elementFromPoint(rect.x + rect.width / 2, rect.y + rect.height / 2);
    expect(item.element().contains(hit)).toBe(true);

    await item.click();
    expect(onPick).toHaveBeenCalledTimes(1);
  });
});
