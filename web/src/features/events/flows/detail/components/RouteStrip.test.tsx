import "@/styles/App.css";
import { afterEach, beforeEach, describe, expect, it, vi } from "vite-plus/test";
import { render } from "vitest-browser-react";
import { RouteStrip, resetRouteStripPlays } from "./RouteStrip";

const route = [
  { lat: 46.5, lng: 11.8 },
  { lat: 46.6, lng: 11.9 },
  { lat: 46.55, lng: 12.1 },
];

const line = (container: Element) => container.querySelector("svg path") as SVGPathElement | null;

beforeEach(resetRouteStripPlays);
afterEach(() => vi.restoreAllMocks());

describe("RouteStrip", () => {
  it("draws the line once and not again on a later visit", async () => {
    const first = await render(<RouteStrip points={route} playKey="e1" label="Route" />);
    await vi.waitFor(() => expect(line(first.container)).not.toBeNull());
    expect(line(first.container)?.getAttribute("stroke-dasharray")).toBe("1");
    await vi.waitFor(() =>
      expect(line(first.container)?.getAttribute("stroke-dashoffset")).toBe("0"),
    );
    expect(line(first.container)?.style.transition).toContain("700ms");
    await first.unmount();

    const second = await render(<RouteStrip points={route} playKey="e1" label="Route" />);
    await vi.waitFor(() => expect(line(second.container)).not.toBeNull());
    expect(line(second.container)?.getAttribute("stroke-dasharray")).toBeNull();
    expect(line(second.container)?.style.transition).toBe("");
  });

  it("is simply there under reduced motion", async () => {
    vi.spyOn(window, "matchMedia").mockImplementation(
      (query) => ({ matches: true, media: query }) as MediaQueryList,
    );
    const screen = await render(<RouteStrip points={route} playKey="e2" label="Route" />);
    await vi.waitFor(() => expect(line(screen.container)).not.toBeNull());
    expect(line(screen.container)?.getAttribute("stroke-dasharray")).toBeNull();
    expect(line(screen.container)?.style.transition).toBe("");
  });

  it("draws nothing without two distinct places", async () => {
    const same = [route[0], route[0]];
    const screen = await render(<RouteStrip points={same} playKey="e3" label="Route" />);
    expect(screen.container.querySelector("svg")).toBeNull();
    const one = await render(<RouteStrip points={[route[0]]} playKey="e4" label="Route" />);
    expect(one.container.querySelector("svg")).toBeNull();
  });
});
