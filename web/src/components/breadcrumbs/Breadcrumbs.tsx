import { Fragment, type ReactNode } from "react";
import { Link } from "react-router-dom";
import { ChevronRight } from "lucide-react";
import { cx } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";
import { useBreadcrumbItems, type BreadcrumbItem } from "./BreadcrumbContext";

export interface BreadcrumbsProps {
  className?: string;
  /** Shown when the page published no trail, so the bar always says where you are. */
  fallback?: BreadcrumbItem[];
}

/**
 * The trail in the top bar: chevron-separated, the current page last in
 * `fg`. Reads what the page published with `useBreadcrumbs`; with nothing
 * published it shows `fallback`, or nothing.
 */
export function Breadcrumbs({ className, fallback }: BreadcrumbsProps): ReactNode {
  const { t } = useI18n();
  const published = useBreadcrumbItems();
  const items = published.length > 0 ? published : (fallback ?? []);
  if (items.length === 0) return null;

  return (
    <nav
      aria-label={t("shell.breadcrumb.label", "Breadcrumb")}
      className={cx("max-w-full min-w-0 overflow-hidden text-caption text-fg-subtle", className)}
    >
      <ol className="flex min-w-0 items-center gap-1 whitespace-nowrap">
        {items.map((item, i) => {
          const isLast = i === items.length - 1;
          return (
            <Fragment key={`${item.to ?? "current"}-${i}`}>
              <li className={cx("min-w-0", isLast ? "truncate" : "shrink-0")}>
                {item.to && !isLast ? (
                  <Link
                    to={item.to}
                    state={item.state}
                    className="touch-target relative rounded-sm transition-colors duration-fast hover:text-fg"
                  >
                    {item.label}
                  </Link>
                ) : (
                  <span
                    className={cx(isLast && "font-medium text-fg")}
                    aria-current={isLast ? "page" : undefined}
                  >
                    {item.label}
                  </span>
                )}
              </li>
              {isLast ? null : (
                <li aria-hidden="true" className="flex shrink-0 items-center">
                  <ChevronRight className="size-3.5" />
                </li>
              )}
            </Fragment>
          );
        })}
      </ol>
    </nav>
  );
}

export default Breadcrumbs;
