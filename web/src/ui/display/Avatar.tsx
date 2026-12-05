import { Avatar as BaseAvatar } from "@base-ui/react/avatar";
import type { ComponentPropsWithRef } from "react";
import { cx } from "../cx";

export type AvatarSize = 20 | 24 | 32 | 64;

export interface AvatarProps extends Omit<ComponentPropsWithRef<"span">, "children"> {
  name: string;
  src?: string | null;
  size?: AvatarSize;
}

const sizeClass: Record<AvatarSize, string> = {
  20: "size-5 text-label",
  24: "size-6 text-label",
  32: "size-8 text-caption",
  64: "size-16 text-title",
};

function initialsOf(name: string): string {
  const parts = name.trim().split(/\s+/).filter(Boolean);
  if (parts.length === 0) return "";
  const letters =
    parts.length === 1
      ? Array.from(parts[0]).slice(0, 2)
      : [Array.from(parts[0])[0], Array.from(parts[parts.length - 1])[0]];
  return letters.join("").toUpperCase();
}

/** A person or Repository mark: the image, or initials when it is missing or fails. */
export function Avatar({ name, src, size = 32, className, ...rest }: AvatarProps) {
  return (
    <BaseAvatar.Root
      data-size={size}
      className={cx(
        "inline-flex shrink-0 items-center justify-center overflow-hidden rounded-full bg-bg-sunken align-middle font-medium text-fg-muted select-none",
        sizeClass[size],
        className,
      )}
      {...rest}
    >
      {src ? <BaseAvatar.Image src={src} alt={name} className="size-full object-cover" /> : null}
      <BaseAvatar.Fallback role="img" aria-label={name}>
        {initialsOf(name)}
      </BaseAvatar.Fallback>
    </BaseAvatar.Root>
  );
}
