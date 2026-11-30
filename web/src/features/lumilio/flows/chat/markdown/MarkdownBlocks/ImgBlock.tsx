import { useState, type ComponentPropsWithoutRef } from "react";
import { Skeleton } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";

type ImgBlockProps = ComponentPropsWithoutRef<"img"> & {
  /** The markdown syntax node the renderer passes; never a DOM attribute. */
  node?: unknown;
};

/** An image in an assistant reply. Photographs are the only pictures, so it
 * sits square-cornered with a quiet caption and a plain failure line. */
export function Img({
  src,
  alt = "",
  title,
  className = "",
  node: _node,
  ...props
}: ImgBlockProps) {
  const { t } = useI18n();
  const [isLoading, setIsLoading] = useState(true);
  const [hasError, setHasError] = useState(false);

  if (!src || typeof src !== "string") return null;

  if (hasError) {
    return (
      <p className="my-2 text-caption text-fg-muted">
        {t("lumilio.markdown.imageFailed", "This image could not be loaded.")}
        {alt ? <span className="ml-1 text-fg-subtle">{alt}</span> : null}
      </p>
    );
  }

  return (
    <figure className="relative my-3">
      {isLoading && <Skeleton className="absolute inset-0 h-full min-h-24 w-full" />}
      <img
        src={src}
        alt={alt}
        title={title}
        className={`h-auto max-w-full ${isLoading ? "opacity-0" : "opacity-100"} ${className}`}
        onLoad={() => setIsLoading(false)}
        onError={() => {
          setIsLoading(false);
          setHasError(true);
        }}
        loading="lazy"
        {...props}
      />
      {alt && !isLoading && (
        <figcaption className="mt-1 text-caption text-fg-subtle">{alt}</figcaption>
      )}
    </figure>
  );
}
