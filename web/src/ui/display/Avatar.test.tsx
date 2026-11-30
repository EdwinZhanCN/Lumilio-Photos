import { describe, expect, it } from "vitest";
import { render } from "vitest-browser-react";
import { Avatar } from "@lumilio/ui";

describe("Avatar", () => {
  it("shows initials without an image", async () => {
    const screen = await render(<Avatar name="Ada Lovelace" />);
    await expect.element(screen.getByText("AL")).toBeVisible();
  });

  it("falls back to initials when the image fails", async () => {
    const screen = await render(<Avatar name="Grace Hopper" src="/missing-avatar.png" />);
    await expect.element(screen.getByText("GH")).toBeVisible();
    expect(screen.container.querySelector("img")).toBeNull();
  });
});
