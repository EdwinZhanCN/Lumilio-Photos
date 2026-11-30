import type { ReactNode } from "react";
import { X } from "lucide-react";
import { IconButton } from "@lumilio/ui";

interface ScopeChipProps {
  children: ReactNode;
  removeLabel: string;
  onRemove: () => void;
}

/** One removable thing in the scope of the next turn: a mode, a selection, a mention. */
export function ScopeChip({ children, removeLabel, onRemove }: ScopeChipProps) {
  return (
    <span className="inline-flex h-7 max-w-full items-center gap-0.5 rounded-md border border-border-strong pl-2 text-caption text-fg">
      <span className="min-w-0 truncate">{children}</span>
      <IconButton
        label={removeLabel}
        icon={<X />}
        size="sm"
        tooltip={false}
        className="size-6"
        onClick={onRemove}
      />
    </span>
  );
}
