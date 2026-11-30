import type { ComponentPropsWithoutRef } from "react";
import { Link as RouterLink } from "react-router-dom";

type LinkBlockProps = ComponentPropsWithoutRef<"a"> & {
  /** The markdown syntax node the renderer passes; never a DOM attribute. */
  node?: unknown;
};

const link = "text-accent-text underline-offset-2 hover:underline";

/** A link in an assistant reply. Paths inside the app navigate in place;
 * everything else opens in a new tab. No third-party icon is fetched for it. */
export function Link({ href, className = "", children, node: _node, ...props }: LinkBlockProps) {
  if (!href) return <span className={className}>{children}</span>;

  if (href.startsWith("/") && !href.startsWith("//")) {
    return (
      <RouterLink to={href} className={`${link} ${className}`}>
        {children}
      </RouterLink>
    );
  }

  const external = /^https?:/i.test(href);
  return (
    <a
      href={href}
      className={`${link} ${className}`}
      target={external ? "_blank" : undefined}
      rel={external ? "noopener noreferrer" : undefined}
      {...props}
    >
      {children}
    </a>
  );
}
