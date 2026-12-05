import { useId, type ReactNode } from "react";
import { cx } from "@lumilio/ui";

export interface SectionProps {
  label: ReactNode;
  /** One sentence that says what the section is. */
  description?: ReactNode;
  /** A quiet control that belongs to the whole section, under the description. */
  action?: ReactNode;
  children: ReactNode;
  className?: string;
}

/**
 * A Ledger section: its label and sentence in a 240 px left column on wide
 * screens, stacked above its content on narrow ones.
 */
export function Section({ label, description, action, children, className }: SectionProps) {
  const labelId = useId();
  return (
    <section
      aria-labelledby={labelId}
      className={cx("grid gap-x-8 gap-y-2 lg:grid-cols-[240px_minmax(0,1fr)]", className)}
    >
      <div className="flex flex-col gap-0.5">
        <h2 id={labelId} className="text-body font-medium text-fg">
          {label}
        </h2>
        {description ? <p className="text-caption text-fg-muted">{description}</p> : null}
        {action ? <div className="pt-2">{action}</div> : null}
      </div>
      <div className="flex min-w-0 flex-col gap-3">{children}</div>
    </section>
  );
}
