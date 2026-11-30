import { useState } from "react";
import { cx } from "@lumilio/ui";
import { useReducedMotion } from "../../model/useReducedMotion";

export interface ContactSheetProps {
  /** Frame image URLs, large frame first. One frame fills the tile. */
  frames: string[];
  className?: string;
}

/** The step between one frame arriving and the next, so the sheet reads as laid out. */
const STAGGER_MS = 80;

function Frame({ src, index, reduced }: { src: string; index: number; reduced: boolean }) {
  // Once a frame has arrived it stays: the moment plays once per frame.
  const [arrived, setArrived] = useState(false);
  return (
    <img
      src={src}
      alt=""
      loading="lazy"
      data-arrived={arrived ? "true" : "false"}
      ref={(node) => {
        if (node?.complete && node.naturalWidth > 0) setArrived(true);
      }}
      onLoad={() => setArrived(true)}
      style={reduced ? undefined : { transitionDelay: `${index * STAGGER_MS}ms` }}
      className={cx(
        "block size-full min-h-0 object-cover",
        !reduced && "transition-opacity duration-slow ease-enter",
        arrived ? "opacity-100" : "opacity-0",
      )}
    />
  );
}

/**
 * An Event as a contact sheet: one large frame and three small ones, 2 px
 * apart, in a 3 to 1 grid. Frames come up once, one after another; under
 * reduced motion they simply appear. With a single frame the sheet is that
 * frame, and cells beyond the frames given stay empty ground.
 */
export function ContactSheet({ frames, className }: ContactSheetProps) {
  const reduced = useReducedMotion();
  const [large, ...rest] = frames;

  if (!large) return <div className={cx("size-full bg-bg-sunken", className)} />;
  if (rest.length === 0) {
    return (
      <div className={cx("size-full bg-bg-sunken", className)}>
        <Frame src={large} index={0} reduced={reduced} />
      </div>
    );
  }
  const small = rest.slice(0, 3);
  return (
    <div className={cx("grid size-full grid-cols-[3fr_1fr] gap-0.5 bg-bg", className)}>
      <div className="min-h-0 bg-bg-sunken">
        <Frame src={large} index={0} reduced={reduced} />
      </div>
      <div className="grid min-h-0 grid-rows-3 gap-0.5">
        {[0, 1, 2].map((slot) => (
          <div key={slot} className="min-h-0 bg-bg-sunken">
            {small[slot] ? <Frame src={small[slot]} index={slot + 1} reduced={reduced} /> : null}
          </div>
        ))}
      </div>
    </div>
  );
}
