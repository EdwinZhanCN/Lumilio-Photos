import { describe, expect, it } from "vitest";
import { render } from "vitest-browser-react";
import { Icon, iconNames, playIconGesture } from "@lumilio/ui";

describe("Icon", () => {
  it("draws every name on the 16-unit grid in the current colour", async () => {
    expect(iconNames.length).toBeGreaterThanOrEqual(30);
    for (const name of iconNames) {
      const screen = await render(<Icon name={name} />);
      const svg = screen.container.querySelector("svg")!;
      expect(svg.getAttribute("viewBox"), name).toBe("0 0 16 16");
      expect(svg.getAttribute("data-icon"), name).toBe(name);
      expect(svg.getAttribute("aria-hidden"), name).toBe("true");
      expect(svg.getAttribute("fill"), name).toBe("currentColor");
      expect(svg.getAttribute("width"), name).toBe("16");
      const paths = svg.querySelectorAll("path");
      expect(paths.length, name).toBeGreaterThan(0);
      for (const path of paths) {
        const fill = path.getAttribute("fill");
        expect(fill === null || fill === "currentColor", name).toBe(true);
        expect(path.hasAttribute("stroke"), name).toBe(false);
        expect(path.getAttribute("d"), name).toBeTruthy();
      }
      expect(svg.hasAttribute("stroke"), name).toBe(false);
      await screen.unmount();
    }
  });

  it("sets 32 px width and height", async () => {
    const screen = await render(<Icon name="trash" size={32} className="text-fg-muted" />);
    const svg = screen.container.querySelector("svg")!;
    expect(svg.getAttribute("width")).toBe("32");
    expect(svg.getAttribute("height")).toBe("32");
    expect(svg.classList.contains("lm-icon")).toBe(true);
    expect(svg.classList.contains("text-fg-muted")).toBe(true);
  });

  it("plays a gesture once through data-icon-play", async () => {
    const screen = await render(
      <button type="button">
        <Icon name="places" />
      </button>,
    );
    const button = screen.container.querySelector("button")!;
    const svg = button.querySelector("svg")!;
    playIconGesture(button);
    expect(svg.hasAttribute("data-icon-play")).toBe(true);
  });
});
