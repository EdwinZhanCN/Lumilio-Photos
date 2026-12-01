import { Tabs as BaseTabs } from "@base-ui/react/tabs";
import type { ReactNode } from "react";
import { cx } from "../cx";

export interface TabItem {
  value: string;
  label: ReactNode;
  /** Shown after the label in muted text, only when greater than zero. */
  count?: number;
  disabled?: boolean;
}

export interface TabsProps {
  value: string;
  onValueChange: (value: string) => void;
  tabs: TabItem[];
  "aria-label": string;
  /** Distinguishes two tab sets on one page that share values. */
  idPrefix?: string;
  className?: string;
}

const tabId = (prefix: string, value: string) => `${prefix}-tab-${value}`;
const panelId = (prefix: string, value: string) => `${prefix}-panel-${value}`;

/** Up to five peer views of one page. Pair with `TabPanel`. */
export function Tabs({
  value,
  onValueChange,
  tabs,
  "aria-label": ariaLabel,
  idPrefix = "ui",
  className,
}: TabsProps) {
  return (
    <BaseTabs.Root value={value} onValueChange={(next) => onValueChange(String(next))}>
      <BaseTabs.List
        activateOnFocus
        aria-label={ariaLabel}
        className={cx("flex gap-5 border-b border-border", className)}
      >
        {tabs.map((tab) => (
          <BaseTabs.Tab
            key={tab.value}
            value={tab.value}
            disabled={tab.disabled}
            id={tabId(idPrefix, tab.value)}
            aria-controls={panelId(idPrefix, tab.value)}
            className={cx(
              "relative inline-flex h-8 cursor-pointer items-center pointer-coarse:h-11 gap-1.5 text-body font-medium text-fg-muted select-none",
              "transition-[color] duration-fast ease-enter hover:text-fg data-active:text-fg",
              "after:absolute after:inset-x-0 after:-bottom-px after:h-0.5 after:bg-fg after:opacity-0",
              "after:transition-opacity after:duration-fast data-active:after:opacity-100",
              "data-disabled:cursor-default data-disabled:text-fg-faint",
            )}
          >
            {tab.label}
            {tab.count !== undefined && tab.count > 0 ? (
              <span className="text-caption font-normal text-fg-subtle tabular-nums">
                {tab.count}
              </span>
            ) : null}
          </BaseTabs.Tab>
        ))}
      </BaseTabs.List>
    </BaseTabs.Root>
  );
}

export interface TabPanelProps {
  value: string;
  /** The current tab value; the panel renders only when it equals `value`. */
  active: string;
  idPrefix?: string;
  className?: string;
  children?: ReactNode;
}

export function TabPanel({ value, active, idPrefix = "ui", className, children }: TabPanelProps) {
  if (value !== active) return null;
  return (
    <div
      role="tabpanel"
      id={panelId(idPrefix, value)}
      aria-labelledby={tabId(idPrefix, value)}
      tabIndex={0}
      className={className}
    >
      {children}
    </div>
  );
}
