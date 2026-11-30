/**
 * The motion recipes. Every floating layer and every pressable control takes
 * its transition from here, so a duration, an easing, or an animated property
 * changes in one place.
 *
 * Tailwind 4 draws `scale-*` and `translate-*` with the individual `scale`
 * and `translate` properties, not `transform`. A transition list must name
 * the property it animates: `transition-[opacity,transform]` next to
 * `scale-95` leaves the scale to jump on the first frame while only the
 * opacity eases. The source-boundary checker rejects that pairing
 * (`transition-property-mismatch`).
 *
 * Entry eases out over the base step; exit is shorter and accelerates, and it
 * barely scales: a layer that is leaving should get out of the way, not
 * perform.
 */

/** A popup anchored to a trigger: menu, popover, select list, tooltip. */
export const popupMotion =
  "origin-(--transform-origin) transition-[opacity,scale] duration-base ease-enter " +
  "data-starting-style:scale-96 data-starting-style:opacity-0 " +
  "data-ending-style:scale-98 data-ending-style:opacity-0 " +
  "data-ending-style:duration-base-exit data-ending-style:ease-exit";

/** A modal panel centred in the viewport. */
export const dialogMotion =
  "origin-center transition-[opacity,scale] duration-slow ease-enter " +
  "data-starting-style:scale-96 data-starting-style:opacity-0 " +
  "data-ending-style:scale-98 data-ending-style:opacity-0 " +
  "data-ending-style:duration-slow-exit data-ending-style:ease-exit";

/** The scrim behind a dialog or drawer. */
export const scrimMotion =
  "transition-opacity duration-slow ease-enter " +
  "data-starting-style:opacity-0 data-ending-style:opacity-0 " +
  "data-ending-style:duration-slow-exit data-ending-style:ease-exit";

/** A panel that slides from an edge; the side adds its own `translate-*` start and end. */
export const edgePanelMotion =
  "transition-[translate] duration-slow ease-enter " +
  "data-ending-style:duration-slow-exit data-ending-style:ease-exit";

/** Press feedback on a control: colours ease, and the control gives a little under the pointer. */
export const pressMotion =
  "transition-[background-color,border-color,color,opacity,scale] duration-fast ease-enter";
