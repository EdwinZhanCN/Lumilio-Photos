import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { Spring, type SpringConfig } from "./spring";

/**
 * A `Spring` owned by a component. `apply` runs on every frame and writes to
 * the DOM; it always sees the latest closure, and React never re-renders for
 * a frame.
 */
export function useSpring(
  initial: number,
  config: SpringConfig,
  apply: (value: number, velocity: number) => void,
  precision?: number,
): Spring {
  const [spring] = useState(() => new Spring(initial, config, precision));
  const applyRef = useRef(apply);
  applyRef.current = apply;

  useLayoutEffect(() => {
    const unsubscribe = spring.subscribe((value, velocity) => applyRef.current(value, velocity));
    // Paint the initial value before the first frame.
    applyRef.current(spring.value, spring.velocity);
    return unsubscribe;
  }, [spring]);

  useEffect(() => () => spring.stop(), [spring]);
  return spring;
}
