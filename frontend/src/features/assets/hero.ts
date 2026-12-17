// "Into an asset and back" (DESIGN.md §3 Moments): the wall's tile and the
// viewer's picture share an nsh `sharedElement` key. The core moves a view
// that comes in from the frame of one with the same key that leaves in the
// same commit (nsh-core 0.10 `core/shared.rs`); under reduced motion it
// places it at once, and the app does not arm the move at all.
//
// `hero` says where the element is. Only a view the element is at carries
// the key, so a wall of thousands of tiles carries none while nothing moves:
//   tile pressed       → { id, at: "wall" }    the tile takes the key
//   viewer laid out    → { id, at: "viewer" }  the tile's keyed picture leaves
//                                              as the viewer's comes in: it grows
//   closed on that id  → { id, at: "wall" }    and back: it shrinks into the tile
//   exit done, paged   → null                 no key anywhere
import { reduceMotion, signal } from "nsh";

export type Hero = { id: string; at: "wall" | "viewer" } | null;
export const hero = signal<Hero>(null);
export const heroKey = (assetId: string) => `asset:${assetId}`;
/** The move's spring: settles in about 350 ms without overshooting the frame. */
export const HERO_MOTION = { type: "spring", stiffness: 320, damping: 34 } as const;

/** Moves the element (no-op under reduced motion, where nothing moves). */
export function moveHero(next: Hero) {
  if (next && reduceMotion()) return;
  hero.set(next);
}
