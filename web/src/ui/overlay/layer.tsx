import { createContext, useContext, useLayoutEffect, useRef, type ReactNode } from "react";

/**
 * Which floating tier the content sits in. `base` is the page; `modal` is
 * inside a dialog or drawer; `lightbox` is inside the fullscreen viewer.
 * Menus and popovers read it to choose a stacking token that clears the
 * layer they were opened from.
 */
export type OverlayLevel = "base" | "modal" | "lightbox";

const OverlayLayerContext = createContext<OverlayLevel>("base");

/** Wrap the content of a fullscreen viewer: `<OverlayLayer level="lightbox">`. */
export function OverlayLayer({ level, children }: { level: OverlayLevel; children: ReactNode }) {
  return <OverlayLayerContext.Provider value={level}>{children}</OverlayLayerContext.Provider>;
}

export function useOverlayLevel(): OverlayLevel {
  return useContext(OverlayLayerContext);
}

/** Positioner class of menus and popovers: above dialogs and the viewer when opened from them. */
export function floatingLayerClass(level: OverlayLevel): string {
  return level === "base" ? "z-dropdown" : "z-tooltip";
}

/** Class of a dialog or drawer layer: above the viewer when opened from it. */
export function modalLayerClass(level: OverlayLevel): string {
  return level === "lightbox" ? "z-lightbox" : "z-modal";
}

const stack: symbol[] = [];

/**
 * Registers an open modal layer. Returns a function that tells whether this
 * layer is the topmost one, so Escape and outside presses close only it even
 * when two dialogs are siblings in the React tree.
 */
export function useLayerStack(open: boolean): () => boolean {
  const id = useRef<symbol>(Symbol("overlay-layer"));
  useLayoutEffect(() => {
    if (!open) return;
    const key = id.current;
    stack.push(key);
    return () => {
      const index = stack.lastIndexOf(key);
      if (index >= 0) stack.splice(index, 1);
    };
  }, [open]);
  return () => stack[stack.length - 1] === id.current;
}
