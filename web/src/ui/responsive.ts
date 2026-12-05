import { useEffect, useState } from "react";

/**
 * The few viewport conditions the interface adapts to. Layout that depends on
 * the space a component has (a Group's columns) uses a container query
 * instead; these are for decisions that belong to the whole window.
 */
export const mediaQueries = {
  /** A phone: below Tailwind's `sm`. Page headers collapse their controls into icons and a menu. */
  phone: "(max-width: 639.98px)",
  /** Below `lg`: the sidebar is a drawer. */
  narrow: "(max-width: 1023.98px)",
  /** A finger, not a mouse: targets grow to 44 px. */
  coarse: "(pointer: coarse)",
  reducedMotion: "(prefers-reduced-motion: reduce)",
} as const;

/** Whether a media query matches, kept current as the window changes. */
export function useMediaQuery(query: string): boolean {
  const [matches, setMatches] = useState(() =>
    typeof window !== "undefined" && typeof window.matchMedia === "function"
      ? window.matchMedia(query).matches
      : false,
  );
  useEffect(() => {
    if (typeof window === "undefined" || typeof window.matchMedia !== "function") return;
    const media = window.matchMedia(query);
    const update = () => setMatches(media.matches);
    update();
    media.addEventListener("change", update);
    return () => media.removeEventListener("change", update);
  }, [query]);
  return matches;
}
