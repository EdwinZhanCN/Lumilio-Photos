import { cx } from "../cx";
import { iconBodies } from "./icons.generated";
import "./icons.css";

/** The closed tier-one set (DESIGN.md "Icons"), generated from `source/icons.ts`. */
export type IconName = keyof typeof iconBodies;

/** Every tier-one icon name, in drawing order. */
export const iconNames = Object.keys(iconBodies) as IconName[];

/**
 * Spread on the element a pointer rests on (a navigation row, a button) so the
 * tier-one icon inside it plays its motion on hover. Motion never follows
 * keyboard focus.
 */
export const iconHostProps = { "data-icon-host": "" } as const;

export interface IconProps {
  name: IconName;
  /** 16 px everywhere; 32 px for an empty state. Whole multiples keep edges sharp. */
  size?: 16 | 32;
  className?: string;
}

/**
 * A tier-one icon: filled rounded planes in the current text colour, so the
 * colour and the state come from the text around it.
 */
export function Icon({ name, size = 16, className }: IconProps) {
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      fill="currentColor"
      fillRule="evenodd"
      aria-hidden="true"
      focusable="false"
      data-icon={name}
      className={cx("lm-icon", className)}
    >
      {iconBodies[name]}
    </svg>
  );
}

const PLAY_MS = 1100;
const playTimers = new WeakMap<Element, ReturnType<typeof setTimeout>>();

/**
 * Plays an icon's gesture once, for a tap on a touch screen where there is no
 * hover. Pass the icon's svg or any element that contains it. Holds (assets,
 * folders, trash, settings) do not play, and reduced motion plays nothing.
 */
export function playIconGesture(element: Element | null): void {
  const svg = element?.matches(".lm-icon") ? element : element?.querySelector(".lm-icon");
  if (!svg) return;
  const pending = playTimers.get(svg);
  if (pending) clearTimeout(pending);
  svg.removeAttribute("data-icon-play");
  void (svg as SVGElement).getBoundingClientRect(); // restart a gesture still running
  svg.setAttribute("data-icon-play", "");
  playTimers.set(
    svg,
    setTimeout(() => {
      svg.removeAttribute("data-icon-play");
      playTimers.delete(svg);
    }, PLAY_MS),
  );
}
