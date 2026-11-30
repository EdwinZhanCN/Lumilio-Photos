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
  /**
   * The area's own root, with no section chosen. On a phone the navigation is
   * then the whole page, a list to drill into; inside a section it gives way
   * to the section, and the breadcrumb leads back.
   */
  atIndex?: boolean;
  /** The active section. */
  children: ReactNode;
}

/**
 * An area with its own left sub-navigation (Settings). On a phone it is a
 * drill-down, as iOS Settings is: the area's root lists the sections, and a
 * section fills the page. A scrolling row of tabs hid most of the sections
 * off-screen with nothing to say they were there.
 *
 * The rail is wide enough for the longest label in both languages, keeps an
 * inset on both sides, and wraps a label that is still too long.
 */
export function AreaNavLayout({
  "aria-label": ariaLabel,
  groups,
  atIndex = false,
  children,
}: AreaNavLayoutProps) {
  return (
    <div className="flex h-full min-h-0 flex-col md:flex-row">
      <nav
        aria-label={ariaLabel}
        className={cx(
          "flex shrink-0 flex-col gap-px overflow-y-auto px-4 py-4 md:w-56 md:border-r md:border-border md:px-3",
          !atIndex && "max-md:hidden",
          atIndex && "max-md:flex-1",
        )}
      >
        {groups.map((group) => (
          <div key={group.label} className="flex flex-col gap-px">
            <span className="px-2 pt-4 pb-1 text-label text-fg-subtle first:pt-0">
              {group.label}
            </span>
            {group.items.map((item) => (
              <NavLink
                key={item.to}
                to={item.to}
                {...iconHostProps}
                className={({ isActive }) =>
                  cx(
                    "flex min-h-8 items-center gap-2.5 rounded-md px-2 py-1.5 text-body transition-colors duration-fast pointer-coarse:min-h-11",
                    isActive
                      ? "md:bg-accent-soft md:font-medium md:text-fg md:[&_svg]:text-accent-text"
                      : "text-fg-muted hover:bg-hover hover:text-fg",
                    "max-md:text-fg",
                  )
                }
              >
                {item.icon ? <Icon name={item.icon} className="shrink-0" /> : null}
                <span className="min-w-0">{item.label}</span>
              </NavLink>
            ))}
          </div>
        ))}
      </nav>
      <div className={cx("min-h-0 min-w-0 flex-1", atIndex && "max-md:hidden")}>{children}</div>
    </div>
  );
}
