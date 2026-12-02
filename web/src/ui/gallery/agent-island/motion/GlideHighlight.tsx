import { useLayoutEffect, useRef, type RefObject } from "react";
import { cx } from "../../..";
import { springs } from "./spring";
import { useSpring } from "./useSpring";

/** Layout offset of `node` inside `ancestor`, ignoring transforms (rows may be mid-stagger). */
function offsetWithin(node: HTMLElement, ancestor: HTMLElement): number {
  let top = 0;
  let current: HTMLElement | null = node;
  while (current && current !== ancestor) {
    top += current.offsetTop;
    const parent = current.offsetParent as HTMLElement | null;
    if (parent && !ancestor.contains(parent) && parent !== ancestor) break;
    current = parent;
  }
  return top;
}

/**
 * One highlight that glides between the rows of a list instead of each row
 * lighting up on its own: it follows the pointer and the arrow keys alike.
 * Rows mark themselves with `data-glide-index`.
 */
export function GlideHighlight({
  listRef,
  activeIndex,
  className,
}: {
  listRef: RefObject<HTMLElement | null>;
  activeIndex: number;
  className?: string;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const shown = useRef(false);
  const lastIndex = useRef<number | null>(null);
  const pose = useRef({ y: 0, h: 0, o: 0 });

  const paint = () => {
    const el = ref.current;
    if (!el) return;
    const { y, h, o } = pose.current;
    el.style.transform = `translate3d(0, ${y}px, 0)`;
    el.style.height = `${Math.max(0, h)}px`;
    el.style.opacity = String(o);
  };
  const y = useSpring(0, springs.snappy, (v) => ((pose.current.y = v), paint()), 0.1);
  const h = useSpring(0, springs.snappy, (v) => ((pose.current.h = v), paint()), 0.1);
  const o = useSpring(0, springs.snappy, (v) => ((pose.current.o = v), paint()), 0.005);

  useLayoutEffect(() => {
    const list = listRef.current;
    const row = list?.querySelector<HTMLElement>(`[data-glide-index="${activeIndex}"]`);
    if (!list || !row) {
      o.set(0);
      shown.current = false;
      return;
    }
    const top = offsetWithin(row, list);
    const height = row.offsetHeight;
    if (!shown.current) {
      // Appear in place; gliding in from the top of the list would be noise.
      y.jump(top);
      h.jump(height);
      shown.current = true;
    } else {
      y.set(top);
      h.set(height);
    }
    o.set(1);
    if (lastIndex.current !== null && lastIndex.current !== activeIndex) {
      // Keep the row in view inside its own scroller, never the page.
      const scroller = row.closest<HTMLElement>("[data-glide-scroll]");
      if (scroller) {
        const rowTop = row.getBoundingClientRect().top - scroller.getBoundingClientRect().top;
        const pad = 8;
        if (rowTop < pad) scroller.scrollBy({ top: rowTop - pad, behavior: "smooth" });
        else if (rowTop + height > scroller.clientHeight - pad) {
          scroller.scrollBy({
            top: rowTop + height - scroller.clientHeight + pad,
            behavior: "smooth",
          });
        }
      }
    }
    lastIndex.current = activeIndex;
  });

  return (
    <div
      ref={ref}
      aria-hidden
      className={cx("pointer-events-none absolute inset-x-0 top-0 rounded-md", className)}
    />
  );
}
