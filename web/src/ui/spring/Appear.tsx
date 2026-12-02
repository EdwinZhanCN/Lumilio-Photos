import { useLayoutEffect, useRef, type HTMLAttributes, type ReactNode } from "react";
import { REST, animatePose, type Pose } from "./presence";
import { springs } from "./spring";

const FROM: Pose = { opacity: 0, y: 8, scale: 0.985, blur: 5 };

/**
 * Brings its content in once, on mount, the way a `Swap` brings in a new
 * piece: up a few pixels and out of a blur. `animate={false}` mounts it at
 * rest (content restored from a previous visit should not perform).
 */
export function Appear({
  animate = true,
  delay = 0,
  from = FROM,
  children,
  ...rest
}: {
  animate?: boolean;
  delay?: number;
  from?: Pose;
  children: ReactNode;
} & HTMLAttributes<HTMLDivElement>) {
  const ref = useRef<HTMLDivElement>(null);
  const shouldAnimate = useRef(animate);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el || !shouldAnimate.current) return;
    animatePose(el, from, REST, { spring: springs.content, delay });
    // Mount only: a later prop change never replays the entrance.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  return (
    <div ref={ref} {...rest}>
      {children}
    </div>
  );
}
