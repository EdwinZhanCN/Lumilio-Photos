import { useEffect, useRef, useState } from "react";

/**
 * The value, but changing at most once per interval: the first change shows at
 * once, later ones wait for the interval to pass and then show the newest. The
 * tray reads its text through this so numbers never flicker.
 */
export function useThrottledValue<T>(value: T, intervalMs: number): T {
  const [shown, setShown] = useState(value);
  const shownAt = useRef(0);
  const newest = useRef(value);

  useEffect(() => {
    newest.current = value;
    const wait = shownAt.current + intervalMs - Date.now();
    if (wait <= 0) {
      shownAt.current = Date.now();
      setShown(value);
      return;
    }
    const timer = window.setTimeout(() => {
      shownAt.current = Date.now();
      setShown(newest.current);
    }, wait);
    return () => window.clearTimeout(timer);
  }, [value, intervalMs]);

  return shown;
}
