import { useEffect, useLayoutEffect, useRef, type ReactNode } from "react";
import { X } from "lucide-react";
import { cx } from "../cx";
import { EXIT_EASING, bake, prefersReducedMotion, springs, usePresenceList } from "../spring";

export interface FoldChipItem {
  key: string;
  label: string;
  /** The mode chip reads stronger than mentions and context. */
  strong?: boolean;
  removeLabel: string;
  onRemove: () => void;
}

/**
 * The mode, mention, and context chips of both agent surfaces: each one
 * unfolds into its row and folds back out of it, so its neighbours glide
 * into the gap instead of jumping.
 */
export function FoldChips({ items }: { items: FoldChipItem[] }) {
  const [present, remove] = usePresenceList(items, (item) => item.key);
  const mounted = useRef(false);
  useEffect(() => {
    mounted.current = true;
  }, []);
  return (
    <>
      {present.map(({ item, key, leaving }) => (
        <FoldChip
          key={key}
          leaving={leaving}
          animateIn={mounted.current}
          strong={item.strong ?? false}
          removeLabel={item.removeLabel}
          onClick={item.onRemove}
          onExited={() => remove(key)}
        >
          {item.label}
        </FoldChip>
      ))}
    </>
  );
}

const CHIP_GAP = 6;

function FoldChip({
  leaving,
  animateIn,
  strong,
  removeLabel,
  onClick,
  onExited,
  children,
}: {
  leaving: boolean;
  animateIn: boolean;
  strong: boolean;
  removeLabel: string;
  onClick: () => void;
  onExited: () => void;
  children: ReactNode;
}) {
  const ref = useRef<HTMLButtonElement>(null);
  const first = useRef(true);
  const exitedRef = useRef(onExited);
  exitedRef.current = onExited;

  useLayoutEffect(() => {
    const el = ref.current;
    const isFirst = first.current;
    first.current = false;
    if (!el || prefersReducedMotion()) {
      if (leaving) exitedRef.current();
      return;
    }
    const folded = {
      marginInlineEnd: `${-(el.offsetWidth + CHIP_GAP)}px`,
      opacity: 0,
      transform: "scale(0.6)",
      filter: "blur(4px)",
    };
    const open = { marginInlineEnd: "0px", opacity: 1, transform: "scale(1)", filter: "blur(0px)" };
    for (const animation of el.getAnimations()) animation.cancel();
    if (leaving) {
      const animation = el.animate([open, folded], {
        duration: 180,
        easing: EXIT_EASING,
        fill: "both",
      });
      animation.finished.then(
        () => exitedRef.current(),
        () => {},
      );
      return;
    }
    if (isFirst && !animateIn) return;
    const { easing, duration } = bake(springs.content);
    const animation = el.animate([folded, open], { duration, easing, fill: "both" });
    animation.finished.then(
      () => animation.cancel(),
      () => {},
    );
    // Runs once on mount and once when the chip starts leaving.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [leaving]);

  return (
    <button
      ref={ref}
      type="button"
      onClick={onClick}
      aria-label={removeLabel}
      title={removeLabel}
      inert={leaving || undefined}
      className={cx(
        "inline-flex h-6 shrink-0 origin-left items-center gap-1 rounded-full border bg-bg-sunken px-2 text-caption",
        "transition-[background-color,border-color] duration-fast ease-enter hover:bg-hover",
        strong ? "border-border-strong font-medium text-fg" : "border-border text-fg",
      )}
    >
      <span className="max-w-32 truncate">{children}</span>
      <X className="size-3 text-fg-subtle" aria-hidden />
    </button>
  );
}
