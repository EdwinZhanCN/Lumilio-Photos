import type { ReactNode } from "react";
import { NavLink } from "react-router-dom";
import { cx, Icon, iconHostProps, type IconName } from "@lumilio/ui";

export interface AreaNavItem {
  to: string;
  label: string;
  icon?: IconName;
}

export interface AreaNavGroup {
  label: string;
  items: AreaNavItem[];
}

export interface AreaNavLayoutProps {
  /** Accessible name of the sub-navigation ("Settings"). */
  "aria-label": string;
  groups: AreaNavGroup[];
  /** The active section. */
  children: ReactNode;
}

/**
 * An area with its own left sub-navigation (Settings). On narrow screens the
 * navigation becomes one scrolling row above the section.
 */
export function AreaNavLayout({ "aria-label": ariaLabel, groups, children }: AreaNavLayoutProps) {
  return (
    <div className="flex h-full min-h-0 flex-col md:flex-row">
      <nav
        aria-label={ariaLabel}
        className="flex shrink-0 gap-1 overflow-x-auto border-b border-border px-2 py-2 md:w-44 md:flex-col md:gap-px md:overflow-x-visible md:overflow-y-auto md:border-r md:border-b-0 md:py-4"
      >
        {groups.map((group) => (
          <div key={group.label} className="flex shrink-0 gap-1 md:flex-col md:gap-px">
            <span className="hidden px-2 pt-3 pb-1 text-label text-fg-subtle first:pt-0 md:block">
              {group.label}
            </span>
            {group.items.map((item) => (
              <NavLink
                key={item.to}
                to={item.to}
                {...iconHostProps}
                className={({ isActive }) =>
                  cx(
                    "flex h-8 shrink-0 items-center gap-2.5 rounded-md px-2 text-body whitespace-nowrap transition-colors duration-fast",
                    isActive
                      ? "bg-accent-soft font-medium text-fg [&_svg]:text-accent-text"
                      : "text-fg-muted hover:bg-hover hover:text-fg",
                  )
                }
              >
                {item.icon ? <Icon name={item.icon} /> : null}
                {item.label}
              </NavLink>
            ))}
          </div>
        ))}
      </nav>
      <div className="min-h-0 min-w-0 flex-1">{children}</div>
    </div>
  );
}
