import { useEffect, useRef, useState } from "react";
import { cx } from "@lumilio/ui";
import type { LumenThumbnail } from "../../model/lumenMap";
import { imageFor } from "./render/imageCache";

interface ThumbnailViewProps {
  thumbnail: LumenThumbnail | null;
  /** The asset's own colour, shown until the picture is ready. */
  color: string;
  /** Edge in CSS pixels. */
  size: number;
  /** What the picture is, for assistive technology. Empty when a control around it carries the name. */
  label: string;
  className?: string;
}

/** One asset's picture, cut from an atlas tile or a single thumbnail. */
export function ThumbnailView({ thumbnail, color, size, label, className }: ThumbnailViewProps) {
  const ref = useRef<HTMLCanvasElement>(null);
  const [version, setVersion] = useState(0);

  useEffect(() => {
    const canvas = ref.current;
    const context = canvas?.getContext("2d");
    if (!canvas || !context) return;
    const ratio = Math.min(window.devicePixelRatio || 1, 2);
    canvas.width = Math.round(size * ratio);
    canvas.height = Math.round(size * ratio);
    context.setTransform(ratio, 0, 0, ratio, 0, 0);
    context.fillStyle = color;
    context.fillRect(0, 0, size, size);
    if (!thumbnail) return;
    const image = imageFor(thumbnail.url, () => setVersion((value) => value + 1));
    if (!image) return;
    const rect = thumbnail.rect;
    if (rect) context.drawImage(image, rect.x, rect.y, rect.w, rect.h, 0, 0, size, size);
    else context.drawImage(image, 0, 0, size, size);
  }, [thumbnail, color, size, version]);

  return (
    <canvas
      ref={ref}
      role={label ? "img" : undefined}
      aria-hidden={label ? undefined : true}
      aria-label={label || undefined}
      className={cx("block shrink-0 rounded-sm", className)}
      style={{ width: size, height: size }}
    />
  );
}
