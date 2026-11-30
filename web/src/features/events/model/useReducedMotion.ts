import { useState } from "react";

const QUERY = "(prefers-reduced-motion: reduce)";

/** Whether the person asked for reduced motion. Read once per mount: a moment plays or not as it arrives. */
export function useReducedMotion(): boolean {
  const [reduced] = useState(() =>
    typeof window !== "undefined" && typeof window.matchMedia === "function"
      ? window.matchMedia(QUERY).matches
      : false,
  );
  return reduced;
}
