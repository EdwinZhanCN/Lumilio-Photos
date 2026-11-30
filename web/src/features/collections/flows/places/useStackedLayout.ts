import { useSyncExternalStore } from "react";

const QUERY = "(max-width: 767px)";

/**
 * True on a phone-width screen, where the Places panel stacks below the map
 * instead of docking beside it.
 */
export function useStackedLayout(): boolean {
  return useSyncExternalStore(
    (notify) => {
      if (typeof window === "undefined" || typeof window.matchMedia !== "function") {
        return () => {};
      }
      const list = window.matchMedia(QUERY);
      list.addEventListener("change", notify);
      return () => list.removeEventListener("change", notify);
    },
    () =>
      typeof window !== "undefined" &&
      typeof window.matchMedia === "function" &&
      window.matchMedia(QUERY).matches,
    () => false,
  );
}
