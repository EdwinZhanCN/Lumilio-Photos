import { useEffect, useState } from "react";

const QUERY = "(min-width: 640px)";

/** True from the `sm` breakpoint: the panel docks beside the map; below it, under the map. */
export function useWideLayout(): boolean {
  const [wide, setWide] = useState(() =>
    typeof window === "undefined" ? true : window.matchMedia(QUERY).matches,
  );
  useEffect(() => {
    const query = window.matchMedia(QUERY);
    const update = () => setWide(query.matches);
    query.addEventListener("change", update);
    return () => query.removeEventListener("change", update);
  }, []);
  return wide;
}
