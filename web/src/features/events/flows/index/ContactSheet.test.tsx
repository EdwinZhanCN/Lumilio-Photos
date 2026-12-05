import "@/styles/App.css";
import { afterEach, describe, expect, it, vi } from "vite-plus/test";
import { render } from "vitest-browser-react";
import { ContactSheet } from "./ContactSheet";

const dot = "data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7";
const four = [`${dot}#a`, `${dot}#b`, `${dot}#c`, `${dot}#d`];

const frameOf = (container: Element, index: number) =>
  container.querySelectorAll("img")[index] as HTMLImageElement;

afterEach(() => vi.restoreAllMocks());

describe("ContactSheet", () => {
  it("lays four frames out as one large and three small", async () => {
    const screen = await render(<ContactSheet frames={four} />);
    expect(screen.container.querySelectorAll("img")).toHaveLength(4);
    const grid = screen.container.firstElementChild as HTMLElement;
    expect(getComputedStyle(grid).gridTemplateColumns.split(" ")).toHaveLength(2);
  });

  it("fills the tile with a single frame and with nothing it was not given", async () => {
    const one = await render(<ContactSheet frames={[four[0]]} />);
    expect(one.container.querySelectorAll("img")).toHaveLength(1);
    const none = await render(<ContactSheet frames={[]} />);
    expect(none.container.querySelectorAll("img")).toHaveLength(0);
  });

  it("brings each frame up once, staggered, and keeps it up", async () => {
    const screen = await render(<ContactSheet frames={four} />);
    const second = frameOf(screen.container, 1);
    expect(second.style.transitionDelay).toBe("80ms");
    second.dispatchEvent(new Event("load"));
    await vi.waitFor(() => expect(second.dataset.arrived).toBe("true"));
    await screen.rerender(<ContactSheet frames={four} />);
    expect(frameOf(screen.container, 1).dataset.arrived).toBe("true");
  });

  it("under reduced motion has no stagger and no transition", async () => {
    vi.spyOn(window, "matchMedia").mockImplementation(
      (query) => ({ matches: true, media: query }) as MediaQueryList,
    );
    const screen = await render(<ContactSheet frames={four} />);
    const second = frameOf(screen.container, 1);
    expect(second.style.transitionDelay).toBe("");
    expect(getComputedStyle(second).transitionDuration).toBe("0s");
  });
});
