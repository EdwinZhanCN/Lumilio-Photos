import { Collapsible } from "@base-ui/react/collapsible";
import { ChevronRight } from "lucide-react";
import type { ReactNode } from "react";
import { cx } from "../cx";

export interface DisclosureProps {
  title: ReactNode;
  defaultOpen?: boolean;
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  className?: string;
  children?: ReactNode;
}

/** A titled section the person can fold away. */
export function Disclosure({
  title,
  defaultOpen,
  open,
  onOpenChange,
  className,
  children,
}: DisclosureProps) {
  return (
    <Collapsible.Root
      defaultOpen={defaultOpen}
      open={open}
      onOpenChange={(next) => onOpenChange?.(next)}
      className={className}
    >
      <Collapsible.Trigger
        className={cx(
          "group inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-md text-body font-medium text-fg",
          "[&_svg]:size-4 [&_svg]:shrink-0",
        )}
      >
        <ChevronRight
          aria-hidden
          className="text-fg-subtle transition-transform duration-fast ease-enter group-data-[panel-open]:rotate-90"
        />
        {title}
      </Collapsible.Trigger>
      <Collapsible.Panel className="pt-1 text-body text-fg">{children}</Collapsible.Panel>
    </Collapsible.Root>
  );
}
