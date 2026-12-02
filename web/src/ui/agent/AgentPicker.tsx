import { useRef, type ReactNode } from "react";
import { cx } from "../cx";
import { GlideHighlight, useStaggerIn } from "../spring";

export interface AgentPickerItem {
  id: string;
  title: ReactNode;
  subtitle?: ReactNode;
  trailing?: ReactNode;
  selected?: boolean;
}

/**
 * The `/` and `@` menus of both agent surfaces. Rows cascade in, one
 * highlight glides between them under pointer and arrow keys alike, and the
 * input keeps focus throughout. It is a listbox the input controls through
 * `aria-activedescendant`.
 */
export function AgentPicker({
  id,
  label,
  items,
  activeIndex,
  empty,
  onHover,
  onPick,
  footer,
  className,
}: {
  /** The listbox id; option ids derive from it. */
  id: string;
  label: string;
  items: AgentPickerItem[];
  activeIndex: number;
  empty: string;
  onHover: (index: number) => void;
  onPick: (index: number) => void;
  footer?: ReactNode;
  className?: string;
}) {
  const listRef = useRef<HTMLUListElement>(null);
  const rootRef = useRef<HTMLDivElement>(null);
  useStaggerIn(rootRef, label, { from: { opacity: 0, y: 8, blur: 4 }, step: 28, delay: 50 });

  return (
    <div ref={rootRef} className={cx("flex min-h-0 flex-1 flex-col", className)}>
      <div
        data-glide-scroll
        className="flex min-h-0 flex-1 flex-col overflow-y-auto overscroll-contain p-2"
      >
        <span data-stagger id={`${id}-label`} className="px-2 pb-1 text-label text-fg-subtle">
          {label}
        </span>
        {items.length === 0 ? (
          <p data-stagger className="px-2 py-6 text-caption text-fg-muted">
            {empty}
          </p>
        ) : (
          <ul
            ref={listRef}
            id={id}
            role="listbox"
            aria-labelledby={`${id}-label`}
            className="relative flex flex-col gap-0.5"
          >
            <GlideHighlight listRef={listRef} activeIndex={activeIndex} className="bg-hover" />
            {items.map((item, index) => (
              <li key={item.id} data-stagger role="presentation" className="relative">
                <button
                  type="button"
                  id={`${id}-${index}`}
                  role="option"
                  aria-selected={index === activeIndex}
                  tabIndex={-1}
                  data-glide-index={index}
                  // The input keeps focus; the pointer only moves the highlight.
                  onPointerDown={(event) => event.preventDefault()}
                  onPointerMove={() => {
                    if (index !== activeIndex) onHover(index);
                  }}
                  onClick={() => onPick(index)}
                  className={cx(
                    "flex w-full items-center justify-between gap-2 rounded-md px-2.5 py-1.5 text-left",
                    "transition-[scale] duration-(--island-spring-duration) ease-(--island-spring) active:scale-[0.985]",
                  )}
                >
                  <div className="min-w-0">
                    <p
                      className={cx(
                        "truncate text-body font-medium transition-colors duration-base ease-enter",
                        item.selected ? "text-accent-text" : "text-fg",
                      )}
                    >
                      {item.title}
                    </p>
                    {item.subtitle ? (
                      <p className="truncate text-caption text-fg-muted">{item.subtitle}</p>
                    ) : null}
                  </div>
                  {item.trailing}
                </button>
              </li>
            ))}
          </ul>
        )}
      </div>
      {footer}
    </div>
  );
}
